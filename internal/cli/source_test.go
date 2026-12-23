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

// remote is the URL of an upstream repo, which needs no approval as its path would.
func remote(up string) string { return "https://git.test" + up }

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
	target := remote(up) + "//docs"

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
	page := read(t, filepath.Join(dir, "summary", "sum-payments docs.md"))
	for _, want := range []string{"kind: summary\n", "connector: git\n", "target: " + target + "\n", "interval: 4w\n", "proposed: false\n", "raw: raw/sum-payments-docs\n", "pulled: " + today() + "\n", "pull_record: '{\"tree\":", "ingested: {}\n"} {
		if !strings.Contains(page, want) {
			t.Errorf("summary page missing %q:\n%s", want, page)
		}
	}
	if read(t, filepath.Join(dir, "raw", "sum-payments-docs", "sub", "b.md")) != "beta\n" {
		t.Error("raw file not pulled")
	}
	if _, err := os.Stat(filepath.Join(dir, "raw", "sum-payments-docs", "logo.png")); !os.IsNotExist(err) {
		t.Error("a non-UTF-8 file was pulled")
	}
	if commitCount(t, dir) != "2" || git(t, dir, "status", "--porcelain") != "" {
		t.Errorf("want one add commit and a clean tree, got %s commits", commitCount(t, dir))
	}
	log := read(t, filepath.Join(dir, "log.md"))
	if !strings.Contains(log, "] add | sum-payments docs\n") || !strings.Contains(log, "- created [[sum-payments docs|payments docs]]\n") {
		t.Errorf("log.md:\n%s", log)
	}

	// A one-off, proposed source of a single file.
	mustRun(t, "add", "git", remote(up)+"//README.md", "--wiki", dir, "--once", "--proposed", "--yes", "--name", "Readme")
	page = read(t, filepath.Join(dir, "summary", "sum-Readme.md"))
	if !strings.HasSuffix(page, "---\n\n# Readme\n") {
		t.Errorf("the heading isn't the title alone:\n%s", page)
	}
	if !strings.Contains(page, "interval: once\n") || !strings.Contains(page, "proposed: true\n") {
		t.Errorf("summary page:\n%s", page)
	}
	if read(t, filepath.Join(dir, "raw", "sum-readme", "README.md")) != "not under docs\n" {
		t.Error("single-file source not pulled")
	}
}

func TestAddFailsOnATakenNameWithoutATerminal(t *testing.T) {
	env(t)
	installFixture(t)
	dir := newWiki(t, "w")
	up := upstream(t, "payments", map[string]string{"a.md": "a\n"})
	write(t, filepath.Join(dir, "entity", "ent-payments.md"), "---\nkind: entity\nparent: \"[[sum-payments|payments]]\"\n---\n")

	// Another page kind's page can have the same title.
	mustRun(t, "add", "git", remote(up), "--wiki", dir, "--once", "--yes")
	before := commitCount(t, dir)
	refused := func(name string, args ...string) {
		t.Helper()
		out, err := run(t, append([]string{"add", "--wiki", dir, "--once", "--yes"}, args...)...)
		if err == nil || !strings.Contains(out, `"`+name+`" is taken`) || !strings.Contains(out, "--name") {
			t.Errorf("want an error naming %q and asking for --name, got %v:\n%s", name, err, out)
		}
		if clean(t, dir); commitCount(t, dir) != before {
			t.Error("a refused add committed")
		}
	}
	refused("sum-payments", "git", remote(up))
	refused("sum-Payments", "git", remote(up), "--name", "Payments") // ignoring case
	mustRun(t, "add", "git", remote(up), "--wiki", dir, "--once", "--yes", "--name", "Payments again")

	// Banned characters are still replaced, but a conflict after that fails too.
	title, valid := "spec-7: Stable keys for region/zone/rack", "spec-7 Stable keys for region zone rack"
	mustRun(t, "add", "fixture", title, "--wiki", dir, "--once", "--yes")
	if page := read(t, filepath.Join(dir, "summary", "sum-"+valid+".md")); !strings.Contains(page, "\n# "+valid+"\n") {
		t.Errorf("summary page:\n%s", page)
	}
	before = commitCount(t, dir)
	refused("sum-"+valid, "fixture", title)
}

func TestAddNeedsItsArgumentsWithoutATerminal(t *testing.T) {
	env(t)
	dir := newWiki(t, "w")
	up := upstream(t, "p", map[string]string{"a.md": "a\n"})
	for _, args := range [][]string{{"add"}, {"add", "git"}, {"add", "git", remote(up), "--yes"}} {
		if out, err := run(t, append(args, "--wiki", dir)...); err == nil || !strings.Contains(out, "missing") {
			t.Errorf("loremd %v: want a missing-argument error, got %v:\n%s", args, err, out)
		}
	}
	if _, err := run(t, "add", "git", remote(up), "--wiki", dir, "--every", "soon", "--yes"); err == nil {
		t.Error("a bad interval was accepted")
	}
	if commitCount(t, dir) != "1" {
		t.Error("a failed add committed")
	}
}

func TestPullOfOneSourceSkipsUnchangedContent(t *testing.T) {
	env(t)
	dir := newWiki(t, "w")
	up := upstream(t, "payments", map[string]string{"docs/a.md": "alpha\n", "docs/sub/b.md": "beta\n", "README.md": "r\n"})
	mustRun(t, "add", "git", remote(up)+"//docs", "--wiki", dir, "--every", "4w", "--yes")
	raw := filepath.Join(dir, "raw", "sum-payments-docs")

	change(t, up, map[string]string{"docs/a.md": "alpha 2\n", "docs/sub/b.md": "", "docs/c.md": "gamma\n"})
	if out := mustRun(t, "pull", "--due", "--wiki", dir); !strings.Contains(out, "Nothing is due") || commitCount(t, dir) != "2" {
		t.Fatalf("pull with nothing due:\n%s", out)
	}

	mustRun(t, "pull", "sum-payments docs", "--wiki", dir)
	if read(t, filepath.Join(raw, "a.md")) != "alpha 2\n" || read(t, filepath.Join(raw, "c.md")) != "gamma\n" {
		t.Error("changed files not pulled")
	}
	if _, err := os.Stat(filepath.Join(raw, "sub", "b.md")); !os.IsNotExist(err) {
		t.Error("file deleted upstream is still in raw/")
	}
	if commitCount(t, dir) != "3" || git(t, dir, "status", "--porcelain") != "" {
		t.Fatalf("want a pull commit and a clean tree, got %s commits", commitCount(t, dir))
	}
	if log := read(t, filepath.Join(dir, "log.md")); !strings.Contains(log, "] pull | sum-payments docs\n") {
		t.Errorf("log.md:\n%s", log)
	}

	// Upstream changes outside the source's folder change nothing in the wiki.
	change(t, up, map[string]string{"README.md": "r2\n"})
	out := mustRun(t, "pull", "sum-Payments Docs", "--wiki", dir)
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
	mustRun(t, "add", "git", remote(fresh), "--wiki", dir, "--every", "1w", "--yes")
	mustRun(t, "add", "git", remote(other), "--wiki", dir, "--once", "--yes")
	change(t, fresh, map[string]string{"a.md": "a2\n"})
	change(t, other, map[string]string{"a.md": "a2\n"})

	summary := func(name, target, interval, extra string) {
		write(t, filepath.Join(dir, "summary", "sum-"+name+".md"), "---\nkind: summary\nconnector: git\ntarget: "+target+"\ninterval: "+interval+"\nproposed: false\nraw: raw/sum-"+strings.ToLower(name)+"\n"+extra+"ingested: {}\n---\n")
	}
	summary("Never", remote(other), "once", "")
	summary("Stale", remote(other), "1w", "pulled: 2000-01-01\n")
	summary("Broken", remote(filepath.Join(t.TempDir(), "gone")), "1w", "pulled: 2000-01-01\npull_record: '{\"tree\":\"old\"}'\n")
	mustRun(t, "commit", "--wiki", dir)
	before := commitCount(t, dir)

	out, err := run(t, "pull", "--due", "--wiki", dir)
	if err == nil || !strings.Contains(out, "Broken") {
		t.Fatalf("want an error naming the failed source, got %v:\n%s", err, out)
	}
	for _, name := range []string{"never", "stale"} {
		if read(t, filepath.Join(dir, "raw", "sum-"+name, "a.md")) != "a2\n" {
			t.Errorf("due source %s not pulled", name)
		}
	}
	for _, name := range []string{"fresh", "other"} {
		if read(t, filepath.Join(dir, "raw", "sum-"+name, "a.md")) != "a\n" {
			t.Errorf("source %s pulled before it was due", name)
		}
	}
	if b := read(t, filepath.Join(dir, "summary", "sum-Broken.md")); !strings.Contains(b, `pull_record: '{"tree":"old"}'`) || !strings.Contains(b, "pulled: 2000-01-01") {
		t.Errorf("failed source lost its pull record:\n%s", b)
	}
	if commitCount(t, dir) == before || git(t, dir, "status", "--porcelain") != "" {
		t.Error("the sources that succeeded weren't committed")
	}
	if log := read(t, filepath.Join(dir, "log.md")); !strings.Contains(log, "] pull | sum-Never, sum-Stale\n") {
		t.Errorf("log.md:\n%s", log)
	}
}

// inHead returns the files committed under path in the wiki at dir.
func inHead(t *testing.T, dir, path string) string {
	t.Helper()
	return git(t, dir, "ls-tree", "-r", "--name-only", "HEAD", "--", path)
}

func TestIgnoredRawFilesAreCommitted(t *testing.T) {
	for name, tc := range map[string]struct{ upstream, wiki, global string }{
		"source's own .gitignore": {upstream: "*.txt\n"},
		"wiki's .gitignore":       {wiki: "raw/\nsummary/\n"},
		"user's global ignores":   {global: "*.txt\n"},
	} {
		t.Run(name, func(t *testing.T) {
			env(t)
			dir := newWiki(t, "w")
			up := upstream(t, "p", map[string]string{"m.md": "m\n"})
			// Force-add, as upstream must to track a file its own .gitignore matches.
			for f, content := range map[string]string{"kept.txt": "one\n", "gone.txt": "g\n", ".gitignore": tc.upstream} {
				write(t, filepath.Join(up, f), content)
				git(t, up, "add", "-f", f)
			}
			git(t, up, "commit", "-q", "-m", "ignored files")
			if tc.wiki != "" {
				write(t, filepath.Join(dir, ".gitignore"), ".loremd/\n"+tc.wiki)
				mustRun(t, "commit", "--wiki", dir)
			}
			if tc.global != "" {
				ignore, config := filepath.Join(t.TempDir(), "ignore"), filepath.Join(t.TempDir(), "config")
				write(t, ignore, tc.global)
				write(t, config, "[core]\n\texcludesFile = "+ignore+"\n")
				t.Setenv("GIT_CONFIG_GLOBAL", config)
			}
			write(t, filepath.Join(dir, ".loremd", "scratch"), "local\n")

			mustRun(t, "add", "git", remote(up), "--wiki", dir, "--once", "--yes")
			if got, want := inHead(t, dir, "raw"), "raw/sum-p/.gitignore\nraw/sum-p/gone.txt\nraw/sum-p/kept.txt\nraw/sum-p/m.md\n"; got != want {
				t.Errorf("after add, committed:\n%swant:\n%s", got, want)
			}
			if inHead(t, dir, "summary") != "summary/sum-p.md\n" {
				t.Error("summary page not committed")
			}
			if log := read(t, filepath.Join(dir, "log.md")); !strings.Contains(log, "- created [[sum-p|p]]\n") {
				t.Errorf("log.md:\n%s", log)
			}

			write(t, filepath.Join(up, "kept.txt"), "two\n")
			write(t, filepath.Join(up, "new.txt"), "n\n")
			git(t, up, "add", "-f", "kept.txt", "new.txt")
			git(t, up, "rm", "-q", "gone.txt")
			git(t, up, "commit", "-q", "-m", "change")
			mustRun(t, "pull", "sum-p", "--wiki", dir)
			if got, want := inHead(t, dir, "raw"), "raw/sum-p/.gitignore\nraw/sum-p/kept.txt\nraw/sum-p/m.md\nraw/sum-p/new.txt\n"; got != want {
				t.Errorf("after pull, committed:\n%swant:\n%s", got, want)
			}
			if git(t, dir, "show", "HEAD:raw/sum-p/kept.txt") != "two\n" {
				t.Error("changed ignored file not committed")
			}
			if got := inHead(t, dir, ".loremd"); got != "" {
				t.Errorf("committed files that must stay ignored:\n%s", got)
			}
		})
	}
}

func TestSourceWithNothingToPullIsAdded(t *testing.T) {
	env(t)
	dir := newWiki(t, "w")
	up := upstream(t, "p", map[string]string{"logo.png": "\x89PNG\x00\xff\xfe"})
	mustRun(t, "add", "git", remote(up), "--wiki", dir, "--once", "--yes")
	if inHead(t, dir, "summary") != "summary/sum-p.md\n" {
		t.Error("summary page not committed")
	}
}

// emptyFolders returns the empty folders under dir.
func emptyFolders(t *testing.T, dir string) []string {
	t.Helper()
	var empty []string
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || !d.IsDir() || path == dir {
			return err
		}
		entries, err := os.ReadDir(path)
		if len(entries) == 0 {
			empty = append(empty, path)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return empty
}

func TestPullSwapsFoldersAndFiles(t *testing.T) {
	env(t)
	dir := newWiki(t, "w")
	up := upstream(t, "p", map[string]string{"x/y.md": "y\n", "x/deep/z.md": "z\n", "old/deep/a.md": "a\n", "keep.md": "k\n"})
	mustRun(t, "add", "git", remote(up), "--wiki", dir, "--once", "--yes")
	raw := filepath.Join(dir, "raw", "sum-p")
	check := func(want string) {
		t.Helper()
		if got := inHead(t, dir, "raw"); got != want {
			t.Errorf("committed:\n%swant:\n%s", got, want)
		}
		if got := emptyFolders(t, raw); len(got) > 0 {
			t.Errorf("empty folders left: %v", got)
		}
		if got := git(t, dir, "status", "--porcelain"); got != "" {
			t.Errorf("tree not clean:\n%s", got)
		}
	}

	// A folder becomes a file, and another folder is gone.
	git(t, up, "rm", "-rq", "x", "old")
	change(t, up, map[string]string{"x": "now a file\n"})
	mustRun(t, "pull", "sum-p", "--wiki", dir)
	check("raw/sum-p/keep.md\nraw/sum-p/x\n")
	if read(t, filepath.Join(raw, "x")) != "now a file\n" {
		t.Error("the new file's content wasn't pulled")
	}

	// The file becomes a folder again.
	git(t, up, "rm", "-q", "x")
	change(t, up, map[string]string{"x/y.md": "y2\n"})
	mustRun(t, "pull", "sum-p", "--wiki", dir)
	check("raw/sum-p/keep.md\nraw/sum-p/x/y.md\n")
	if read(t, filepath.Join(raw, "x", "y.md")) != "y2\n" {
		t.Error("the new folder's content wasn't pulled")
	}

	// A pull that finds nothing changed still clears a leftover empty folder.
	if err := os.MkdirAll(filepath.Join(raw, "left", "over"), 0o755); err != nil {
		t.Fatal(err)
	}
	mustRun(t, "pull", "sum-p", "--wiki", dir)
	check("raw/sum-p/keep.md\nraw/sum-p/x/y.md\n")
}

func TestPullRecoversFromALeftoverEmptyFolder(t *testing.T) {
	env(t)
	dir := newWiki(t, "w")
	up := upstream(t, "p", map[string]string{"keep.md": "k\n"})
	mustRun(t, "add", "git", remote(up), "--wiki", dir, "--once", "--yes")
	x := filepath.Join(dir, "raw", "sum-p", "x")
	if err := os.MkdirAll(filepath.Join(x, "deep"), 0o755); err != nil {
		t.Fatal(err)
	}
	change(t, up, map[string]string{"x": "now a file\n"})
	mustRun(t, "pull", "sum-p", "--wiki", dir)
	if read(t, x) != "now a file\n" {
		t.Error("the new file's content wasn't pulled")
	}
}
