package wiki_test

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/linaking/loremd/internal/connector"
	"github.com/linaking/loremd/internal/wiki"
)

// fake is a connector that records what it was handed and writes the files it's given.
type fake struct {
	got    connector.Request
	files  map[string]string
	result connector.Pull
	err    error
}

func (f *fake) Describe() (connector.Description, error) { return connector.Description{}, nil }
func (f *fake) Preview(connector.Request) (connector.Preview, error) {
	return connector.Preview{}, nil
}
func (f *fake) Pull(req connector.Request) (connector.Pull, error) {
	f.got = req
	for name, content := range f.files {
		p := filepath.Join(req.Dir, name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(content), 0o644)
	}
	return f.result, f.err
}

func testWiki(t *testing.T) *wiki.Wiki {
	t.Helper()
	for k, v := range map[string]string{
		"GIT_AUTHOR_NAME": "Ada", "GIT_AUTHOR_EMAIL": "ada@example.com",
		"GIT_COMMITTER_NAME": "Ada", "GIT_COMMITTER_EMAIL": "ada@example.com",
		"GIT_CONFIG_GLOBAL": "/dev/null",
	} {
		t.Setenv(k, v)
	}
	w, err := wiki.Init(filepath.Join(t.TempDir(), "w"), "w")
	if err != nil {
		t.Fatal(err)
	}
	return w
}

func put(t *testing.T, path, content string) {
	t.Helper()
	os.MkdirAll(filepath.Dir(path), 0o755)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func get(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

const rfcPage = `---
kind: summary
description: The payments RFC.
parent: "[[ent-Payments|Payments]]"
connector: fake
target: rfc-12
interval: 4w
proposed: true
raw: raw/sum-rfc-12
pulled: 2026-11-01
pull_record: '{"v": 1,  "spacing":"kept"}'
ingested: {}
---

# RFC 12

Body the agent wrote.
`

func onlySource(t *testing.T, w *wiki.Wiki) *wiki.Source {
	t.Helper()
	srcs, err := w.Sources()
	if err != nil || len(srcs) != 1 {
		t.Fatalf("Sources: %v, %v", srcs, err)
	}
	return srcs[0]
}

var today = time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)

func TestPullHandsBackTheRecordAndStoresTheNewOneUnchanged(t *testing.T) {
	w := testWiki(t)
	page := filepath.Join(w.Root, "summary", "sum-RFC 12.md")
	put(t, page, rfcPage)
	put(t, filepath.Join(w.Root, "raw", "sum-rfc-12", "old.md"), "gone upstream\n")
	put(t, filepath.Join(w.Root, "raw", "sum-rfc-12", "keep.md"), "kept\n")

	f := &fake{
		files:  map[string]string{"rfc-12.md": "new text\n", "sub/a.md": "a\n"},
		result: connector.Pull{Deleted: []string{"old.md"}, PullRecord: json.RawMessage(`{"v":2,  "x":[1]}`)},
	}
	if err := w.Pull(onlySource(t, w), f, today); err != nil {
		t.Fatal(err)
	}
	if string(f.got.PullRecord) != `{"v": 1,  "spacing":"kept"}` || f.got.Target != "rfc-12" || f.got.Message != "pull" || f.got.Protocol != 1 {
		t.Errorf("connector was handed %+v", f.got)
	}
	raw := filepath.Join(w.Root, "raw", "sum-rfc-12")
	if get(t, filepath.Join(raw, "rfc-12.md")) != "new text\n" || get(t, filepath.Join(raw, "sub", "a.md")) != "a\n" || get(t, filepath.Join(raw, "keep.md")) != "kept\n" {
		t.Error("raw files not written as pulled")
	}
	if _, err := os.Stat(filepath.Join(raw, "old.md")); !os.IsNotExist(err) {
		t.Error("file deleted upstream is still in raw/")
	}
	got := get(t, page)
	for _, want := range []string{`pull_record: '{"v":2,  "x":[1]}'`, "pulled: 2026-12-22", `parent: "[[ent-Payments|Payments]]"`, "\n# RFC 12\n\nBody the agent wrote.\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("summary page missing %q:\n%s", want, got)
		}
	}
	if src := onlySource(t, w); src.PullRecord != `{"v":2,  "x":[1]}` {
		t.Errorf("record read back as %q", src.PullRecord)
	}
}

func TestCompletePullDeletesWhatItDidntReturn(t *testing.T) {
	w := testWiki(t)
	put(t, filepath.Join(w.Root, "summary", "sum-RFC 12.md"), rfcPage)
	put(t, filepath.Join(w.Root, "raw", "sum-rfc-12", "old.md"), "gone\n")
	f := &fake{files: map[string]string{"new.md": "n\n"}, result: connector.Pull{Complete: true, PullRecord: json.RawMessage(`1`)}}
	if err := w.Pull(onlySource(t, w), f, today); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(w.Root, "raw", "sum-rfc-12", "old.md")); !os.IsNotExist(err) {
		t.Error("complete pull left a file it didn't return")
	}
}

func TestFailedPullKeepsTheOldRecordAndRawFiles(t *testing.T) {
	w := testWiki(t)
	page := filepath.Join(w.Root, "summary", "sum-RFC 12.md")
	put(t, page, rfcPage)
	put(t, filepath.Join(w.Root, "raw", "sum-rfc-12", "keep.md"), "kept\n")
	f := &fake{files: map[string]string{"keep.md": "half-written\n"}, err: errors.New("upstream down")}
	if err := w.Pull(onlySource(t, w), f, today); err == nil {
		t.Fatal("failed pull returned no error")
	}
	if get(t, page) != rfcPage || get(t, filepath.Join(w.Root, "raw", "sum-rfc-12", "keep.md")) != "kept\n" {
		t.Error("failed pull changed the summary page or raw files")
	}
}

func TestPullRefusesPathsOutsideTheSourcesRawFolder(t *testing.T) {
	w := testWiki(t)
	victim := filepath.Join(w.Root, "schema.md")
	before := get(t, victim)
	for _, tc := range []struct{ raw, deleted string }{
		{"raw/sum-rfc-12", "../../schema.md"},
		{"../w", "x"},
		{"raw", "x"},
		{"summary", "x"},
	} {
		put(t, filepath.Join(w.Root, "summary", "sum-RFC 12.md"), strings.Replace(rfcPage, "raw: raw/sum-rfc-12", "raw: "+tc.raw, 1))
		f := &fake{result: connector.Pull{Deleted: []string{tc.deleted}, PullRecord: json.RawMessage(`1`)}}
		if err := w.Pull(onlySource(t, w), f, today); err == nil {
			t.Errorf("raw %q, deleted %q: pull succeeded", tc.raw, tc.deleted)
		}
	}
	if get(t, victim) != before {
		t.Fatal("a pull wrote outside raw/")
	}
}

func TestDue(t *testing.T) {
	for _, tc := range []struct {
		interval, pulled string
		due              bool
	}{
		{"once", "", true},
		{"once", "2026-01-01", false},
		{"4w", "", true},
		{"4w", "2026-11-24", true},  // exactly 28 days
		{"4w", "2026-11-25", false}, // 27 days
		{"7d", "2026-12-15", true},
		{"7d", "2026-12-16", false},
	} {
		s := &wiki.Source{Interval: tc.interval, Pulled: tc.pulled}
		if got, err := s.Due(today); err != nil || got != tc.due {
			t.Errorf("interval %s pulled %q: due %v, %v; want %v", tc.interval, tc.pulled, got, err, tc.due)
		}
	}
	if _, err := (&wiki.Source{Interval: "soon"}).Due(today); err == nil {
		t.Error("a bad interval was accepted")
	}
}

func TestHalfAppliedPullIsUndone(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root ignores file permissions")
	}
	w := testWiki(t)
	page := filepath.Join(w.Root, "summary", "sum-RFC 12.md")
	put(t, page, rfcPage)
	put(t, filepath.Join(w.Root, "raw", "sum-rfc-12", "keep.md"), "kept\n")
	if _, _, err := w.Commit("add", "sum-RFC 12"); err != nil {
		t.Fatal(err)
	}
	// The connector succeeds, but the summary page can't be written.
	if err := os.Chmod(page, 0o444); err != nil {
		t.Fatal(err)
	}
	f := &fake{files: map[string]string{"keep.md": "changed\n", "new.md": "n\n"}, result: connector.Pull{PullRecord: json.RawMessage(`1`)}}
	if err := w.Pull(onlySource(t, w), f, today); err == nil {
		t.Fatal("pull succeeded without writing its summary page")
	}
	raw := filepath.Join(w.Root, "raw", "sum-rfc-12")
	if get(t, filepath.Join(raw, "keep.md")) != "kept\n" {
		t.Error("changed raw file not restored")
	}
	if _, err := os.Stat(filepath.Join(raw, "new.md")); !os.IsNotExist(err) {
		t.Error("new raw file not removed")
	}
}

func TestHalfAppliedPullIsUndoneForIgnoredFiles(t *testing.T) {
	w := testWiki(t)
	page := filepath.Join(w.Root, "summary", "sum-RFC 12.md")
	raw := filepath.Join(w.Root, "raw", "sum-rfc-12")
	put(t, page, rfcPage)
	put(t, filepath.Join(raw, ".gitignore"), "*.txt\nbuild/\n")
	put(t, filepath.Join(raw, "keep.txt"), "kept\n")
	put(t, filepath.Join(raw, "gone.txt"), "still here\n")
	other := filepath.Join(w.Root, "raw", "other", "ignored.txt")
	put(t, filepath.Join(w.Root, "raw", "other", ".gitignore"), "*.txt\n")
	put(t, other, "another source's\n")
	if _, _, err := w.Commit("add", "sum-RFC 12", onlySource(t, w)); err != nil {
		t.Fatal(err)
	}
	src := onlySource(t, w)
	// The connector succeeds, but the summary page can't be updated.
	put(t, page, "no frontmatter\n")
	f := &fake{
		files:  map[string]string{"keep.txt": "changed\n", "new.txt": "n\n", "build/out.md": "o\n"},
		result: connector.Pull{Deleted: []string{"gone.txt"}, PullRecord: json.RawMessage(`1`)},
	}
	if err := w.Pull(src, f, today); err == nil {
		t.Fatal("pull succeeded without updating its summary page")
	}
	if get(t, filepath.Join(raw, "keep.txt")) != "kept\n" || get(t, filepath.Join(raw, "gone.txt")) != "still here\n" {
		t.Error("ignored raw files not restored")
	}
	for _, name := range []string{"new.txt", "build"} {
		if _, err := os.Stat(filepath.Join(raw, name)); !os.IsNotExist(err) {
			t.Errorf("%s not removed", name)
		}
	}
	if get(t, other) != "another source's\n" {
		t.Error("undoing one source's pull touched another's files")
	}
}

// A raw folder name can arrive from a teammate's push, so git must not read it as a pattern.
func TestARawFolderNameIsNotAPattern(t *testing.T) {
	w := testWiki(t)
	page := filepath.Join(w.Root, "summary", "sum-RFC 12.md")
	other := filepath.Join(w.Root, "raw", "other", "a.md")
	put(t, page, strings.Replace(rfcPage, "raw: raw/sum-rfc-12", `raw: "raw/*"`, 1))
	put(t, other, "a\n")
	src := onlySource(t, w)
	put(t, page, "no frontmatter\n")
	if err := w.Pull(src, &fake{files: map[string]string{"b.md": "b\n"}, result: connector.Pull{PullRecord: json.RawMessage(`1`)}}, today); err == nil {
		t.Fatal("pull succeeded without updating its summary page")
	}
	if get(t, other) != "a\n" {
		t.Error("undoing the pull touched another source's files")
	}
}

func TestCommitReportsAGitFailureAndUndoesItsLogEntry(t *testing.T) {
	w := testWiki(t)
	log := filepath.Join(w.Root, "log.md")
	before := get(t, log)
	hook := filepath.Join(w.Root, ".git", "hooks", "pre-commit")
	put(t, hook, "#!/bin/sh\nexit 1\n")
	if err := os.Chmod(hook, 0o755); err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(w.Root, "entity", "ent-A.md"), "---\nkind: entity\n---\n")
	if _, committed, err := w.Commit("edit", "hand edits"); err == nil || committed {
		t.Errorf("a refused git commit gave committed %v, error %v", committed, err)
	}
	if get(t, log) != before {
		t.Error("log.md kept the entry of a commit that failed")
	}
}

func TestHalfAppliedPullIsUndoneWhenFoldersAndFilesSwap(t *testing.T) {
	w := testWiki(t)
	page := filepath.Join(w.Root, "summary", "sum-RFC 12.md")
	raw := filepath.Join(w.Root, "raw", "sum-rfc-12")
	put(t, page, rfcPage)
	put(t, filepath.Join(raw, "folder", "a.md"), "a\n")
	put(t, filepath.Join(raw, "file"), "f\n")
	if _, _, err := w.Commit("add", "sum-RFC 12", onlySource(t, w)); err != nil {
		t.Fatal(err)
	}
	src := onlySource(t, w)
	// The connector succeeds, but the summary page can't be updated.
	put(t, page, "no frontmatter\n")
	f := &fake{
		files:  map[string]string{"folder": "now a file\n", "file/b.md": "b\n"},
		result: connector.Pull{Deleted: []string{"folder/a.md", "file"}, PullRecord: json.RawMessage(`1`)},
	}
	if err := w.Pull(src, f, today); err == nil || !strings.Contains(err.Error(), "no frontmatter") {
		t.Fatalf("want the pull to fail on its summary page, got %v", err)
	}
	if get(t, filepath.Join(raw, "folder", "a.md")) != "a\n" || get(t, filepath.Join(raw, "file")) != "f\n" {
		t.Error("raw files not restored")
	}
}

func TestAsName(t *testing.T) {
	for in, want := range map[string]string{
		"a/b: c": "a b c",
		". .x|y": "x y",
		"[[#^]]": "",
		"fine":   "fine",
	} {
		got := wiki.AsName(in)
		if got != want || (got != "" && wiki.ValidName(got) != nil) {
			t.Errorf("AsName(%q) = %q, want %q", in, got, want)
		}
	}
}
