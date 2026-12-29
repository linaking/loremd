package connector

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func put(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestFileTargets(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	for _, f := range []string{"n/a.md", "n/b.txt", "n/sub/c.md", "n/sub/deep/d.md", "n/.env", "n/.git/x.md", "n/odd[1].md", "secret/key.md"} {
		put(t, filepath.Join(home, f), f)
	}
	put(t, filepath.Join(home, "n/logo.md"), "\x89PNG\xff\xfe")
	for link, to := range map[string]string{"n/link.md": "secret/key.md", "n/linked": "secret"} {
		if err := os.Symlink(filepath.Join(home, to), filepath.Join(home, link)); err != nil {
			t.Fatal(err)
		}
	}

	for _, tc := range []struct {
		target, title string
		want          []string // nil means an error
	}{
		{"~/n/a.md", "a", []string{"a.md"}},
		{home + "/n/a.md", "a", []string{"a.md"}},
		{"~/n/.env", "env", []string{".env"}},
		{"~/n", "n", []string{"a.md", "b.txt", "odd[1].md", "sub/c.md", "sub/deep/d.md"}},
		{"~/n/*.md", "n", []string{"a.md", "odd[1].md"}},
		{"~/n/**/*.md", "n", []string{"a.md", "odd[1].md", "sub/c.md", "sub/deep/d.md"}},
		{"~/n/**", "n", []string{"a.md", "b.txt", "odd[1].md", "sub/c.md", "sub/deep/d.md"}},
		{"~/n/*/*.md", "n", []string{"sub/c.md"}},
		{"~/n/.e*", "n", []string{".env"}},
		{"~/n/odd[1].md", "odd[1]", []string{"odd[1].md"}},
		{"~/*/a.md", filepath.Base(home), []string{"n/a.md"}},
		{"~/n/{a.md,sub}", "n", []string{"a.md", "sub/c.md", "sub/deep/d.md"}},
		{"~/n/{.env,sub/deep}", "n", []string{".env", "sub/deep/d.md"}},
		{"~/n/{*.txt,sub/c.md}", "n", []string{"b.txt", "sub/c.md"}},
		{"~/{n/a.md,secret}", filepath.Base(home), []string{"n/a.md", "secret/key.md"}},
		{"~/n/{link.md,linked}", "", nil},
		{"~/n/logo.md", "", nil},
		{"~/n/*.pdf", "", nil},
		{"~/n/[", "", nil},
		{"~/gone", "", nil},
		{"n/a.md", "", nil},
		{"", "", nil},
	} {
		p, err := File{}.Preview(Request{Target: tc.target})
		if (err != nil) != (tc.want == nil) || !slices.Equal(p.Files, tc.want) || p.Title != tc.title {
			t.Errorf("%q: got %q %q, %v; want %q %q", tc.target, p.Title, p.Files, err, tc.title, tc.want)
		}
	}
}

func TestCommandTitle(t *testing.T) {
	for command, want := range map[string]string{
		"gh issue list -R a/b | cat": "gh issue list -R a b cat",
		"./run.sh":                   "run.sh",
		"echo 'x: y'\necho z":        "echo x y echo z",
	} {
		if got := commandTitle(command); got != want {
			t.Errorf("%q: got %q, want %q", command, got, want)
		}
	}
}
