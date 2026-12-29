//go:build linux || darwin

package cli_test

import (
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// pulled lists the files in the wiki's raw folders.
func pulled(t *testing.T, wiki string) (names []string) {
	t.Helper()
	root := filepath.Join(wiki, "raw")
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() && !strings.HasPrefix(d.Name(), ".") {
			_, name, _ := strings.Cut(filepath.ToSlash(strings.TrimPrefix(p, root+string(filepath.Separator))), "/")
			names = append(names, name)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return names
}

// TestAddBrowsesForFiles leaves a file target empty, goes back to the prompt once,
// then marks a folder and a file in the picker.
func TestAddBrowsesForFiles(t *testing.T) {
	env(t)
	dir := newWiki(t, "w")
	src := filepath.Join(t.TempDir(), "docs")
	for _, f := range []string{"sub/c.md", "a.md", "b.md"} {
		write(t, filepath.Join(src, f), f+"\n")
	}
	t.Chdir(src)

	screen, answer, wait := startCLI(t, "add", "file", "--wiki", dir, "--once", "--proposed=false", "--yes")
	answer("empty: browse", "\r")
	answer("Pick files and folders", "\x1b")
	answer("empty: browse", "\r")
	answer("Pick files and folders", down+" "+down+" \r")
	answer("Approve this", "y")
	wait()

	out := mustRun(t, "sources", "--wiki", dir)
	if !strings.Contains(out, src+"/{a.md,sub}") {
		t.Errorf("sources:\n%s\noutput:\n%q", out, screen())
	}
	if got, want := pulled(t, dir), []string{"a.md", "sub/c.md"}; !slices.Equal(got, want) {
		t.Errorf("pulled %q, want %q", got, want)
	}
}

// TestAddBrowsesACheckout picks a checkout, then paths under different folders of it.
func TestAddBrowsesACheckout(t *testing.T) {
	env(t)
	dir := newWiki(t, "w")
	up := upstream(t, "payments", map[string]string{".gitignore": "secret.md\n", "docs/a.md": "a\n", "docs/b.md": "b\n", "README.md": "r\n"})
	write(t, filepath.Join(up, "secret.md"), "s\n")
	t.Chdir(filepath.Join(up, "docs"))

	screen, answer, wait := startCLI(t, "add", "git", "--wiki", dir, "--once", "--proposed=false", "--yes")
	answer("empty: browse", "\r")
	answer("Pick a git checkout", "\r")
	// Open docs, mark docs/a.md, then README.md, the last entry.
	answer("Pick paths", down+"l"+down+" G \r")
	answer("Branch of its origin", "\r")
	answer("Approve this", "y")
	wait()

	out := mustRun(t, "sources", "--wiki", dir)
	if !strings.Contains(out, "//{README.md,docs/a.md}") {
		t.Errorf("sources:\n%s\noutput:\n%q", out, screen())
	}
	if got, want := pulled(t, dir), []string{"README.md", "docs/a.md"}; !slices.Equal(got, want) {
		t.Errorf("pulled %q, want %q", got, want)
	}
	if strings.Contains(screen(), "secret.md") {
		t.Errorf("an ignored file was offered:\n%q", screen())
	}
}

// TestAddPickerRefusesAndCancels goes above the starting folder, picks a name that
// can't be stored beside another, then cancels.
func TestAddPickerRefusesAndCancels(t *testing.T) {
	env(t)
	dir := newWiki(t, "w")
	src := t.TempDir()
	for _, f := range []string{"inner/a.md", "b,c.md"} {
		write(t, filepath.Join(src, f), f+"\n")
	}
	t.Chdir(filepath.Join(src, "inner"))

	screen, answer, _ := startCLI(t, "add", "file", "--wiki", dir, "--once", "--proposed=false", "--yes")
	answer("empty: browse", "\r")
	answer("Pick files and folders", "\x7f") // up, with the cursor on inner
	answer("b,c.md", " "+down+" \r")
	answer("would be read as target syntax", "\x03")
	answer("user aborted", "")

	if out := mustRun(t, "sources", "--wiki", dir); strings.Contains(out, src) {
		t.Errorf("a cancelled add left a source:\n%s\noutput:\n%q", out, screen())
	}
}

func TestAddAsksForTextWhenAccessible(t *testing.T) {
	env(t)
	t.Setenv("ACCESSIBLE", "1")
	dir := newWiki(t, "w")
	src := filepath.Join(t.TempDir(), "a.md")
	write(t, src, "a\n")

	screen, answer, wait := startCLI(t, "add", "file", "--wiki", dir, "--once", "--proposed=false", "--yes")
	answer("Target", src+"\r")
	answer("Approve this", "y\r")
	wait()
	if strings.Contains(screen(), "browse") {
		t.Errorf("a picker was offered:\n%q", screen())
	}
}
