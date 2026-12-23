package connector

import (
	"encoding/json"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestSplitTargetAndTitle(t *testing.T) {
	for _, tc := range []struct{ target, repo, path, title string }{
		{"https://github.com/org/payments.git//docs/adr", "https://github.com/org/payments.git", "docs/adr", "payments docs adr"},
		{"https://github.com/org/payments", "https://github.com/org/payments", "", "payments"},
		{"git@github.com:org/payments.git//README.md/", "git@github.com:org/payments.git", "README.md", "payments README.md"},
		{"/srv/repos/notes//guide", "/srv/repos/notes", "guide", "notes guide"},
		{"file:///srv/repos/notes", "file:///srv/repos/notes", "", "notes"},
	} {
		repo, path, err := splitTarget(tc.target)
		if err != nil || repo != tc.repo || path != tc.path {
			t.Errorf("%s: got %q %q %v, want %q %q", tc.target, repo, path, err, tc.repo, tc.path)
		}
		if got := (&clone{repo: repo, path: path}).title(); got != tc.title {
			t.Errorf("%s: title %q, want %q", tc.target, got, tc.title)
		}
	}
	for _, bad := range []string{"", "//docs", "https://host/repo//../etc"} {
		if _, _, err := splitTarget(bad); err == nil {
			t.Errorf("%q: accepted", bad)
		}
	}
}

func TestMatchGlob(t *testing.T) {
	const pat = "{dev,operator}/**/*.md"
	for name, want := range map[string]bool{
		"dev/a.md": true, "operator/x/y/b.md": true, "dev/a.svg": false, "user/a.md": false, "dev": false,
	} {
		if matchGlob(pat, name) != want {
			t.Errorf("%s ~ %s: want %v", pat, name, want)
		}
	}
	if got := expandBraces("a/{x,y/{1,2}}/z"); strings.Join(got, " ") != "a/x/z a/y/1/z a/y/2/z" {
		t.Errorf("expandBraces: %q", got)
	}
	for p, want := range map[string]string{"website/docs/{dev,op}/**/*.md": "website/docs", "**/*.md": "", "docs/adr": "docs/adr"} {
		if got := globPrefix(p); got != want {
			t.Errorf("globPrefix(%q) = %q, want %q", p, got, want)
		}
	}
	if _, _, err := splitTarget("/repo//docs/[a"); err == nil {
		t.Error("bad glob accepted")
	}
}

// testRepo is a new repo that serves partial clones, and a function committing files to it.
func testRepo(t *testing.T) (string, func(map[string]string)) {
	t.Helper()
	repo := t.TempDir()
	gitT := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", repo, "-c", "user.name=t", "-c", "user.email=t@t"}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	gitT("init", "-q")
	gitT("config", "uploadpack.allowFilter", "true")
	return repo, func(files map[string]string) {
		t.Helper()
		for name, content := range files {
			p := filepath.Join(repo, name)
			os.MkdirAll(filepath.Dir(p), 0o755)
			os.WriteFile(p, []byte(content), 0o644)
		}
		gitT("add", "--all")
		gitT("commit", "-q", "-m", "change")
	}
}

func TestPreviewAndPullCloneAndFetchOnce(t *testing.T) {
	repo, commit := testRepo(t)
	// b and c are the same blob.
	commit(map[string]string{"docs/a.md": "a\n", "docs/b.md": "b\n", "docs/x/c.md": "b\n", "out.md": "out\n"})
	for _, tc := range []struct {
		path          string
		files, absent int
	}{{"//docs/**/*.md", 3, 1}, {"//docs", 3, 1}, {"//docs/a.md", 1, 2}, {"", 4, 0}} {
		trace := filepath.Join(t.TempDir(), "trace")
		t.Setenv("GIT_TRACE", trace)
		g := &Git{}
		target := "file://" + repo + tc.path
		p, err := g.Preview(Request{Target: target})
		if err != nil || len(p.Files) != tc.files {
			t.Fatalf("%q: preview %q %v", tc.path, p.Files, err)
		}
		dir := g.kept.dir
		if res, err := g.Pull(Request{Target: target, Dir: t.TempDir()}); err != nil || !res.Complete {
			t.Fatalf("%q: pull %v", tc.path, err)
		}
		log, err := os.ReadFile(trace)
		if err != nil {
			t.Fatal(err)
		}
		for _, cmd := range []string{"clone", "fetch"} {
			if n := strings.Count(string(log), "built-in: git "+cmd+" "); n != 1 {
				t.Errorf("%q: %d runs of git %s", tc.path, n, cmd)
			}
		}
		t.Setenv("GIT_TRACE", "0")
		out, err := runGit(dir, "rev-list", "--objects", "--all", "--missing=print")
		if n := strings.Count(out, "?"); err != nil || n != tc.absent {
			t.Errorf("%q: %d blobs not fetched, want %d (%v)", tc.path, n, tc.absent, err)
		}
		if err := g.Close(); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(dir); !os.IsNotExist(err) {
			t.Errorf("%q: clone left behind: %v", tc.path, err)
		}
	}
}

func TestPullTakesThePreviewedCommit(t *testing.T) {
	repo, commit := testRepo(t)
	commit(map[string]string{"a.md": "old\n"})
	g := &Git{}
	defer g.Close()
	if _, err := g.Preview(Request{Target: "file://" + repo}); err != nil {
		t.Fatal(err)
	}
	commit(map[string]string{"a.md": "new\n"})
	dir := t.TempDir()
	if _, err := g.Pull(Request{Target: "file://" + repo, Dir: dir}); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "a.md")); string(b) != "old\n" {
		t.Errorf("pulled %q %v", b, err)
	}
}

// A server that ignores the filter gives a full clone.
func TestPreviewWithoutFiltering(t *testing.T) {
	repo, commit := testRepo(t)
	commit(map[string]string{"docs/a.md": "a\n"})
	if _, err := runGit(repo, "config", "uploadpack.allowFilter", "false"); err != nil {
		t.Fatal(err)
	}
	g := &Git{}
	defer g.Close()
	if p, err := g.Preview(Request{Target: "file://" + repo + "//docs"}); err != nil || len(p.Files) != 1 {
		t.Errorf("preview %q %v", p.Files, err)
	}
}

func TestPullGlobTarget(t *testing.T) {
	repo, commit := testRepo(t)
	commit(map[string]string{
		"site/docs/dev/a.md":        "a\n",
		"site/docs/operator/x/b.md": "b\n",
		"site/docs/dev/d.svg":       "<svg/>\n",
		"site/docs/user/c.md":       "c\n",
	})
	pull := func(rec json.RawMessage) (Pull, []string) {
		t.Helper()
		dir := t.TempDir()
		p, err := (&Git{}).Pull(Request{Target: "file://" + repo + "//site/docs/{dev,operator}/**/*.md", Dir: dir, PullRecord: rec})
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		filepath.WalkDir(dir, func(p string, d fs.DirEntry, _ error) error {
			if !d.IsDir() {
				rel, _ := filepath.Rel(dir, p)
				got = append(got, filepath.ToSlash(rel))
			}
			return nil
		})
		slices.Sort(got)
		return p, got
	}
	first, got := pull(nil)
	if !first.Complete || strings.Join(got, " ") != "dev/a.md operator/x/b.md" {
		t.Fatalf("first pull wrote %q (complete %v)", got, first.Complete)
	}
	commit(map[string]string{"site/docs/user/c.md": "c2\n", "site/docs/dev/d.svg": "<svg2/>\n"})
	if p, got := pull(first.PullRecord); p.Complete || got != nil || string(p.PullRecord) != string(first.PullRecord) {
		t.Errorf("an unmatched change counted as a change: %q %s", got, p.PullRecord)
	}
	commit(map[string]string{"site/docs/dev/a.md": "a2\n"})
	if p, _ := pull(first.PullRecord); !p.Complete || string(p.PullRecord) == string(first.PullRecord) {
		t.Errorf("a matched change was missed: %s", p.PullRecord)
	}
}

func TestRedact(t *testing.T) {
	got := redact([]string{"clone", "https://tok@example.com/r.git", "https://u:pw@example.com/r.git", "git@example.com:r.git"})
	want := []string{"clone", "https://redacted@example.com/r.git", "https://redacted@example.com/r.git", "git@example.com:r.git"}
	if !slices.Equal(got, want) {
		t.Errorf("redact = %q, want %q", got, want)
	}
}
