package cli_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// upstream makes a git repo named name holding files, and returns its path.
func upstream(t *testing.T, name string, files map[string]string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), name)
	git(t, t.TempDir(), "init", "-q", dir)
	change(t, dir, files)
	return dir
}

// change writes files (an empty value deletes the file) and commits them upstream.
func change(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		if content == "" {
			git(t, dir, "rm", "-q", name)
			continue
		}
		write(t, filepath.Join(dir, name), content)
	}
	git(t, dir, "add", "--all")
	git(t, dir, "commit", "-q", "-m", "change")
}

func today() string { return time.Now().Format("2006-01-02") }

func TestAddPreviewsThenAddsAGitSource(t *testing.T) {
	env(t)
	dir := newWiki(t, "w")
	up := upstream(t, "payments", map[string]string{
		"README.md":      "not under docs\n",
		"docs/a.md":      "alpha\n",
		"docs/sub/b.md":  "beta\n",
		"docs/logo.png":  "\x89PNG\x00\xff\xfe",
		"docs/notes.txt": "text\n",
	})
	target := up + "//docs"

	out, err := run(t, "add", "git", target, "--wiki", dir, "--every", "4w")
	if err == nil || !strings.Contains(out, "--yes") {
		t.Fatalf("add without --yes and no terminal: want a preview and an error asking for --yes, got %v:\n%s", err, out)
	}
	for _, want := range []string{"payments docs", "a.md", "sub/b.md", "notes.txt"} {
		if !strings.Contains(out, want) {
			t.Errorf("preview missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "README") || strings.Contains(out, "logo.png") {
		t.Errorf("preview lists a file the pull won't write:\n%s", out)
	}
	if commitCount(t, dir) != "1" || git(t, dir, "status", "--porcelain") != "" {
		t.Fatal("unconfirmed add changed the wiki")
	}

	mustRun(t, "add", "git", target, "--wiki", dir, "--every", "4w", "--yes")
	page := read(t, filepath.Join(dir, "summary", "payments docs.md"))
	for _, want := range []string{"kind: summary\n", "connector: git\n", "target: " + target + "\n", "interval: 4w\n", "proposed: false\n", "raw: raw/payments-docs\n", "pulled: " + today() + "\n", "pull_record: '{\"tree\":", "ingested: {}\n"} {
		if !strings.Contains(page, want) {
			t.Errorf("summary page missing %q:\n%s", want, page)
		}
	}
	if read(t, filepath.Join(dir, "raw", "payments-docs", "sub", "b.md")) != "beta\n" {
		t.Error("raw file not pulled")
	}
	if _, err := os.Stat(filepath.Join(dir, "raw", "payments-docs", "logo.png")); !os.IsNotExist(err) {
		t.Error("a non-UTF-8 file was pulled")
	}
	if commitCount(t, dir) != "2" || git(t, dir, "status", "--porcelain") != "" {
		t.Errorf("want one add commit and a clean tree, got %s commits", commitCount(t, dir))
	}
	log := read(t, filepath.Join(dir, "log.md"))
	if !strings.Contains(log, "] add | payments docs\n") || !strings.Contains(log, "- created [[payments docs]]\n") {
		t.Errorf("log.md:\n%s", log)
	}

	// A one-off, proposed source of a single file.
	mustRun(t, "add", "git", up+"//README.md", "--wiki", dir, "--once", "--proposed", "--yes", "--name", "Readme")
	page = read(t, filepath.Join(dir, "summary", "Readme.md"))
	if !strings.Contains(page, "interval: once\n") || !strings.Contains(page, "proposed: true\n") {
		t.Errorf("summary page:\n%s", page)
	}
	if read(t, filepath.Join(dir, "raw", "readme", "README.md")) != "not under docs\n" {
		t.Error("single-file source not pulled")
	}
}

func TestAddNamesASourceWhoseTitleIsTaken(t *testing.T) {
	env(t)
	dir := newWiki(t, "w")
	up := upstream(t, "payments", map[string]string{"a.md": "a\n"})
	write(t, filepath.Join(dir, "entity", "payments.md"), "---\nkind: entity\n---\n")

	mustRun(t, "add", "git", up, "--wiki", dir, "--once", "--yes")
	if _, err := os.Stat(filepath.Join(dir, "summary", "payments (source).md")); err != nil {
		t.Fatalf("taken title didn't fall back to the suggestion: %v", err)
	}
	if out, err := run(t, "add", "git", up, "--wiki", dir, "--once", "--yes"); err == nil || !strings.Contains(out, "--name") {
		t.Fatalf("suggestion taken too: want an error asking for --name, got %v:\n%s", err, out)
	}
	if _, err := run(t, "add", "git", up, "--wiki", dir, "--once", "--yes", "--name", "Payments"); err == nil {
		t.Fatal("--name of a taken name (ignoring case) succeeded")
	}
	mustRun(t, "add", "git", up, "--wiki", dir, "--once", "--yes", "--name", "Payments again")
}

func TestAddNeedsItsArgumentsWithoutATerminal(t *testing.T) {
	env(t)
	dir := newWiki(t, "w")
	up := upstream(t, "p", map[string]string{"a.md": "a\n"})
	for _, args := range [][]string{{"add"}, {"add", "git"}, {"add", "git", up, "--yes"}} {
		if out, err := run(t, append(args, "--wiki", dir)...); err == nil || !strings.Contains(out, "missing") {
			t.Errorf("loremd %v: want a missing-argument error, got %v:\n%s", args, err, out)
		}
	}
	if _, err := run(t, "add", "git", up, "--wiki", dir, "--every", "soon", "--yes"); err == nil {
		t.Error("a bad interval was accepted")
	}
	if commitCount(t, dir) != "1" {
		t.Error("a failed add committed")
	}
}

func TestPullRefreshesOneSourceAndSkipsUnchangedContent(t *testing.T) {
	env(t)
	dir := newWiki(t, "w")
	up := upstream(t, "payments", map[string]string{"docs/a.md": "alpha\n", "docs/sub/b.md": "beta\n", "README.md": "r\n"})
	mustRun(t, "add", "git", up+"//docs", "--wiki", dir, "--every", "4w", "--yes")
	raw := filepath.Join(dir, "raw", "payments-docs")

	change(t, up, map[string]string{"docs/a.md": "alpha 2\n", "docs/sub/b.md": "", "docs/c.md": "gamma\n"})
	if out := mustRun(t, "pull", "--wiki", dir); !strings.Contains(out, "Nothing is due") || commitCount(t, dir) != "2" {
		t.Fatalf("pull with nothing due:\n%s", out)
	}

	mustRun(t, "pull", "payments docs", "--wiki", dir)
	if read(t, filepath.Join(raw, "a.md")) != "alpha 2\n" || read(t, filepath.Join(raw, "c.md")) != "gamma\n" {
		t.Error("changed files not pulled")
	}
	if _, err := os.Stat(filepath.Join(raw, "sub", "b.md")); !os.IsNotExist(err) {
		t.Error("file deleted upstream is still in raw/")
	}
	if commitCount(t, dir) != "3" || git(t, dir, "status", "--porcelain") != "" {
		t.Fatalf("want a pull commit and a clean tree, got %s commits", commitCount(t, dir))
	}
	if log := read(t, filepath.Join(dir, "log.md")); !strings.Contains(log, "] pull | payments docs\n") {
		t.Errorf("log.md:\n%s", log)
	}

	// Upstream changes outside the source's folder change nothing in the wiki.
	change(t, up, map[string]string{"README.md": "r2\n"})
	out := mustRun(t, "pull", "Payments Docs", "--wiki", dir)
	if commitCount(t, dir) != "3" || git(t, dir, "status", "--porcelain") != "" {
		t.Fatalf("unchanged content made a diff:\n%s\n%s", out, git(t, dir, "status", "--porcelain"))
	}
	if _, err := run(t, "pull", "nope", "--wiki", dir); err == nil {
		t.Error("pulling an unknown source succeeded")
	}
}

func TestPullTakesWhatsDueAndReportsFailuresByName(t *testing.T) {
	env(t)
	dir := newWiki(t, "w")
	fresh := upstream(t, "fresh", map[string]string{"a.md": "a\n"})
	other := upstream(t, "other", map[string]string{"a.md": "a\n"})
	mustRun(t, "add", "git", fresh, "--wiki", dir, "--every", "1w", "--yes")
	mustRun(t, "add", "git", other, "--wiki", dir, "--once", "--yes")
	change(t, fresh, map[string]string{"a.md": "a2\n"})
	change(t, other, map[string]string{"a.md": "a2\n"})

	summary := func(name, target, interval, extra string) {
		write(t, filepath.Join(dir, "summary", name+".md"), "---\nkind: summary\nconnector: git\ntarget: "+target+"\ninterval: "+interval+"\nproposed: false\nraw: raw/"+strings.ToLower(name)+"\n"+extra+"ingested: {}\n---\n")
	}
	summary("Never", other, "once", "")
	summary("Stale", other, "1w", "pulled: 2000-01-01\n")
	summary("Broken", filepath.Join(t.TempDir(), "gone"), "1w", "pulled: 2000-01-01\npull_record: '{\"tree\":\"old\"}'\n")
	mustRun(t, "commit", "--wiki", dir)
	before := commitCount(t, dir)

	out, err := run(t, "pull", "--wiki", dir)
	if err == nil || !strings.Contains(out, "Broken") {
		t.Fatalf("want an error naming the failed source, got %v:\n%s", err, out)
	}
	for _, name := range []string{"never", "stale"} {
		if read(t, filepath.Join(dir, "raw", name, "a.md")) != "a2\n" {
			t.Errorf("due source %s not pulled", name)
		}
	}
	for _, name := range []string{"fresh", "other"} {
		if read(t, filepath.Join(dir, "raw", name, "a.md")) != "a\n" {
			t.Errorf("source %s pulled before it was due", name)
		}
	}
	if b := read(t, filepath.Join(dir, "summary", "Broken.md")); !strings.Contains(b, `pull_record: '{"tree":"old"}'`) || !strings.Contains(b, "pulled: 2000-01-01") {
		t.Errorf("failed source lost its pull record:\n%s", b)
	}
	if commitCount(t, dir) == before || git(t, dir, "status", "--porcelain") != "" {
		t.Error("the sources that succeeded weren't committed")
	}
	if log := read(t, filepath.Join(dir, "log.md")); !strings.Contains(log, "] pull | Never, Stale\n") {
		t.Errorf("log.md:\n%s", log)
	}
}
