package cli_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func drop(t *testing.T, dir, path, content string) {
	t.Helper()
	full := filepath.Join(dir, "raw", path)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, full, content)
}

func TestIngestAdoptsDroppedFiles(t *testing.T) {
	env(t)
	dir := newWiki(t, "w")
	drop(t, dir, "My Notes.md", "a\n")
	drop(t, dir, "talk/deep/slides.md", "b\n")
	drop(t, dir, "talk/.DS_Store", "\x00\xff")
	head := commitCount(t, dir)

	plan := mustRun(t, "ingest", "--plan", "--wiki", dir)
	for _, want := range []string{"--from 'sum-My Notes:My Notes.md'", "sum-talk: deep/slides.md"} {
		if !strings.Contains(plan, want) {
			t.Errorf("plan lacks %q:\n%s", want, plan)
		}
	}
	if commitCount(t, dir) != head || !exists(filepath.Join(dir, "raw", "My Notes.md")) || exists(summary(dir, "talk")) {
		t.Fatal("--plan changed the wiki")
	}
	// A bad --from moves nothing.
	if _, err := run(t, "ingest", "--print", "--from", "sum-nope", "--wiki", dir); err == nil || exists(summary(dir, "talk")) {
		t.Fatalf("bad --from: %v", err)
	}

	doc := mustRun(t, "ingest", "--print", "--wiki", dir)
	if got, want := batchOf(doc), "sum-my-notes/My Notes.md sum-talk/deep/slides.md"; got != want {
		t.Fatalf("batch %q, want %q", got, want)
	}
	if exists(filepath.Join(dir, "raw", "My Notes.md")) || exists(filepath.Join(dir, "raw", "talk", "deep")) {
		t.Error("a second copy is left")
	}
	if !exists(filepath.Join(dir, "raw", "talk", ".DS_Store")) {
		t.Error("the dotfile is gone")
	}
	mustRun(t, "commit", "--wiki", dir)
	mustRun(t, "lint", "--wiki", dir)
	if got := git(t, dir, "ls-files", "raw"); strings.Contains(got, "DS_Store") {
		t.Errorf("committed the dotfile: %s", got)
	}
	if page := read(t, summary(dir, "talk")); strings.Contains(page, "connector:") || strings.Contains(page, "target:") {
		t.Errorf("summary page names a connector:\n%s", page)
	}

	mustRun(t, "pull", "--due", "--wiki", dir)
	mustRun(t, "pull", "sum-talk", "--wiki", dir)
	mustRun(t, "pull", "--pending", "sum-talk", "--wiki", dir)
	mustRun(t, "sources", "--wiki", dir)
	for _, flag := range [][]string{{"--once"}, {"--every", "7d"}, {"--target", "x"}} {
		if _, err := run(t, append([]string{"sources", "edit", "sum-talk", "--wiki", dir}, flag...)...); err == nil {
			t.Errorf("sources edit %v was accepted", flag)
		}
	}
	mustRun(t, "sources", "edit", "sum-talk", "--proposed", "--wiki", dir)
	mustRun(t, "rename", "sum-talk", "Talk 2", "--wiki", dir)
	if got := git(t, dir, "ls-files", "raw"); !strings.Contains(got, "raw/sum-talk-2/deep/slides.md") {
		t.Errorf("after rename: %s", got)
	}
}

func TestIngestRefusesWhatItCantAdopt(t *testing.T) {
	env(t)
	dir := newWiki(t, "w")
	addSource(t, dir, "beta", map[string]string{"a.md": "a\n"})
	for name, setup := range map[string]func(){
		"binary":               func() { drop(t, dir, "pics/x.png", "\xff\xfe") },
		"symlink":              func() { os.Symlink("/etc/hostname", filepath.Join(dir, "raw", "link")) },
		"inside a source":      func() { drop(t, dir, "sum-beta/new.md", "n\n") },
		"modified":             func() { drop(t, dir, "sum-beta/a.md", "changed\n") },
		"deleted":              func() { os.Remove(filepath.Join(dir, "raw", "sum-beta", "a.md")) },
		"taken name":           func() { drop(t, dir, "beta.md", "b\n") },
		"same name twice":      func() { drop(t, dir, "ok.txt", "b\n") },
		"a name it can't have": func() { drop(t, dir, "a#b.md", "b\n") },
	} {
		t.Run(name, func(t *testing.T) {
			drop(t, dir, "ok.md", "fine\n")
			setup()
			before := git(t, dir, "status", "--porcelain", "-uall")
			if out, err := run(t, "ingest", "--print", "--wiki", dir); err == nil {
				t.Errorf("accepted:\n%s", out)
			}
			if after := git(t, dir, "status", "--porcelain", "-uall"); after != before {
				t.Errorf("changed the wiki:\n%s\nthen\n%s", before, after)
			}
			git(t, dir, "clean", "-qfdx", "--", "raw")
			git(t, dir, "checkout", "-q", "--", "raw")
		})
	}
}

func TestFailedAdoptionPutsTheFilesBack(t *testing.T) {
	env(t)
	dir := newWiki(t, "w")
	drop(t, dir, "talk/a.md", "a\n")
	write(t, filepath.Join(dir, ".git", "hooks", "pre-commit"), "#!/bin/sh\nexit 1\n")
	if err := os.Chmod(filepath.Join(dir, ".git", "hooks", "pre-commit"), 0o755); err != nil {
		t.Fatal(err)
	}
	before := git(t, dir, "status", "--porcelain", "-uall")
	if _, err := run(t, "ingest", "--print", "--wiki", dir); err == nil {
		t.Fatal("ingest passed a failing hook")
	}
	if after := git(t, dir, "status", "--porcelain", "-uall"); after != before {
		t.Errorf("not put back:\n%s\nthen\n%s", before, after)
	}
}
