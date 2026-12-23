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

func TestPullGlobTarget(t *testing.T) {
	repo := t.TempDir()
	gitT := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", repo, "-c", "user.name=t", "-c", "user.email=t@t"}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	commit := func(files map[string]string) {
		t.Helper()
		for name, content := range files {
			p := filepath.Join(repo, name)
			os.MkdirAll(filepath.Dir(p), 0o755)
			os.WriteFile(p, []byte(content), 0o644)
		}
		gitT("add", "--all")
		gitT("commit", "-q", "-m", "change")
	}
	gitT("init", "-q")
	commit(map[string]string{
		"site/docs/dev/a.md":        "a\n",
		"site/docs/operator/x/b.md": "b\n",
		"site/docs/dev/d.svg":       "<svg/>\n",
		"site/docs/user/c.md":       "c\n",
	})
	pull := func(rec json.RawMessage) (Pull, []string) {
		t.Helper()
		dir := t.TempDir()
		p, err := Git{}.Pull(Request{Target: "file://" + repo + "//site/docs/{dev,operator}/**/*.md", Dir: dir, PullRecord: rec})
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
