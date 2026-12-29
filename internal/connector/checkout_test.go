package connector

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t"}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(out)
}

// snapshot is every file under dir with its content: the working tree and all of
// .git, except the objects and refs a tracking fetch may add.
func snapshot(t *testing.T, dir string) string {
	t.Helper()
	var b strings.Builder
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && d.IsDir() && (strings.HasSuffix(p, "/.git/objects") || strings.HasSuffix(p, "/.git/refs/loremd")) {
			return filepath.SkipDir
		}
		if err != nil || d.IsDir() {
			return err
		}
		c, err := os.ReadFile(p)
		b.WriteString(p + "\x00" + string(c) + "\x00")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func TestOnlyLocalGitTargetsNeedApproval(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	for target, want := range map[string]bool{
		"https://host/org/repo//docs": false,
		"git@host:org/repo.git":       false,
		"/srv/repo":                   true,
		"~/code/foo//docs":            true,
		"~/code/foo#dev":              true,
		"file:///srv/repo":            true,
		"../repo":                     true,
		"./a:b":                       true,
		"repo":                        true,
		"":                            true,
	} {
		if NeedsApproval("git", target) != want {
			t.Errorf("%q: want approval %v", target, want)
		}
	}
	got, err := Git{}.ApprovalText("~/code/foo#fix/x//docs/*.md")
	if want := home + "/code/foo//docs/*.md (branch fix/x of its origin)"; err != nil || got != want {
		t.Errorf("approval text %q, %v; want %q", got, err, want)
	}
}

func TestTrackTarget(t *testing.T) {
	if got, err := Track("~/foo//docs/**/*.md", "fix/x"); err != nil || got != "~/foo#fix/x//docs/**/*.md" {
		t.Errorf("got %q, %v", got, err)
	}
	for _, bad := range []string{"https://host/repo", "file:///srv/repo", "~/foo#dev//docs"} {
		if got, err := Track(bad, "main"); err == nil {
			t.Errorf("%q: accepted as %q", bad, got)
		}
	}
}

func TestUntrackedCheckoutIsReadFromDisk(t *testing.T) {
	repo := filepath.Join(t.TempDir(), "foo")
	gitIn(t, t.TempDir(), "init", "-q", repo)
	for name, content := range map[string]string{
		".gitignore": "*.log\n", "docs/a.md": "a\n", "docs/sub/b.md": "b\n", "docs/gone.md": "g\n",
		"docs/logo.md": "\xff\xfe", "swapped/k.md": "k\n", "README.md": "r\n",
	} {
		put(t, filepath.Join(repo, name), content)
	}
	secret := t.TempDir()
	put(t, filepath.Join(secret, "k.md"), "secret\n")
	if err := os.Symlink(filepath.Join(secret, "k.md"), filepath.Join(repo, "docs", "link.md")); err != nil {
		t.Fatal(err)
	}
	gitIn(t, repo, "add", "--all")
	gitIn(t, repo, "commit", "-q", "-m", "c")
	put(t, filepath.Join(repo, "docs/a.md"), "edited\n")
	put(t, filepath.Join(repo, "docs/new.md"), "n\n")
	put(t, filepath.Join(repo, "docs/x.log"), "ignored\n")
	os.Remove(filepath.Join(repo, "docs/gone.md"))
	before := snapshot(t, repo)

	for _, tc := range []struct {
		path string
		want []string // nil means an error
	}{
		{"", []string{".gitignore", "README.md", "docs/a.md", "docs/new.md", "docs/sub/b.md", "swapped/k.md"}},
		{"//docs", []string{"a.md", "new.md", "sub/b.md"}},
		{"//docs/a.md", []string{"a.md"}},
		{"//README.md", []string{"README.md"}},
		{"//docs/**/{a,b}.md", []string{"a.md", "sub/b.md"}},
		{"//docs/x.log", nil},
		{"//{docs/sub,swapped}", []string{"docs/sub/b.md", "swapped/k.md"}},
		{"//docs/{sub,a.md}", []string{"a.md", "sub/b.md"}},
		{"//doc", nil},
	} {
		p, err := (&Git{}).Preview(Request{Target: repo + tc.path})
		if (err != nil) != (tc.want == nil) || !slices.Equal(p.Files, tc.want) {
			t.Errorf("%q: got %q, %v; want %q", tc.path, p.Files, err, tc.want)
		}
	}
	dir := t.TempDir()
	if p, err := (&Git{}).Pull(Request{Target: repo + "//docs", Dir: dir}); err != nil || !p.Complete {
		t.Fatalf("pull: %+v, %v", p, err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "a.md")); string(b) != "edited\n" {
		t.Errorf("a.md = %q, want the uncommitted edit", b)
	}
	if snapshot(t, repo) != before {
		t.Error("reading the checkout changed it")
	}

	// A folder of the checkout isn't its top, and a tracked folder swapped for a
	// symlink must not lead outside.
	if _, err := (&Git{}).Preview(Request{Target: repo + "/docs"}); err == nil || !strings.Contains(err.Error(), "//") {
		t.Errorf("a folder inside a checkout: %v", err)
	}
	os.RemoveAll(filepath.Join(repo, "swapped"))
	if err := os.Symlink(secret, filepath.Join(repo, "swapped")); err != nil {
		t.Fatal(err)
	}
	if p, err := (&Git{}).Preview(Request{Target: repo + "//swapped"}); err == nil {
		t.Errorf("followed a symlink out of the checkout: %q", p.Files)
	}
}

func TestTrackingFollowsTheOriginAndLeavesTheCheckoutAlone(t *testing.T) {
	tmp := t.TempDir()
	up, repo := filepath.Join(tmp, "up"), filepath.Join(tmp, "foo")
	gitIn(t, tmp, "init", "-q", "-b", "main", up)
	commit := func(name, content string) {
		t.Helper()
		put(t, filepath.Join(up, name), content)
		gitIn(t, up, "add", "--all")
		gitIn(t, up, "commit", "-q", "-m", "c")
	}
	commit("docs/a.md", "one\n")
	gitIn(t, up, "branch", "dev")
	gitIn(t, tmp, "clone", "-q", up, repo)
	gitIn(t, repo, "remote", "set-url", "origin", "../up") // relative to the checkout
	gitIn(t, repo, "config", "fetch.prune", "true")
	gitIn(t, repo, "switch", "-q", "-c", "mine")
	put(t, filepath.Join(repo, "docs/a.md"), "staged\n")
	gitIn(t, repo, "add", "--all")
	put(t, filepath.Join(repo, "docs/a.md"), "local edit\n")
	before := snapshot(t, repo)

	pull := func(branch string, last Pull) (Pull, string) {
		t.Helper()
		dir := t.TempDir()
		p, err := (&Git{}).Pull(Request{Target: repo + "#" + branch + "//docs", Dir: dir, PullRecord: last.PullRecord})
		if err != nil {
			t.Fatal(err)
		}
		b, _ := os.ReadFile(filepath.Join(dir, "a.md"))
		return p, string(b)
	}
	first, got := pull("main", Pull{})
	if got != "one\n" {
		t.Errorf("pulled %q, want the origin's main", got)
	}
	if p, _ := pull("main", first); p.Complete || string(p.PullRecord) != string(first.PullRecord) {
		t.Error("an unchanged branch was pulled again")
	}
	gitIn(t, up, "tag", "v1")
	commit("docs/a.md", "two\n") // main moves ahead; dev doesn't
	if p, got := pull("main", first); !p.Complete || got != "two\n" {
		t.Errorf("after main moved: complete %v, %q", p.Complete, got)
	}
	if _, got := pull("dev", Pull{}); got != "one\n" {
		t.Errorf("dev: pulled %q", got)
	}
	for _, bad := range []string{"nope", "*", "main:refs/heads/mine", ""} {
		if _, err := (&Git{}).Preview(Request{Target: repo + "#" + bad}); err == nil {
			t.Errorf("branch %q was accepted", bad)
		}
	}
	if refs := gitIn(t, repo, "for-each-ref", "--format=%(refname)", "refs/loremd"); refs != "refs/loremd/dev\nrefs/loremd/main\n" {
		t.Errorf("loremd's refs: %q", refs)
	}
	// HEAD, index, working tree, every other ref and FETCH_HEAD: byte for byte.
	if snapshot(t, repo) != before {
		t.Error("tracking changed the checkout")
	}
}
