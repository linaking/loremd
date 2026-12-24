//go:build linux || darwin

package cli_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// styledWiki has a source whose name and target try to send escape sequences.
func styledWiki(t *testing.T) string {
	t.Helper()
	env(t)
	dir := newWiki(t, "w")
	write(t, filepath.Join(dir, "pages", "sum-Evil\x1b[2J.md"), "---\nkind: summary\nsource_kind: command\ntarget: \"echo \\e[2J "+strings.Repeat("x", 200)+"END\"\ninterval: once\n---\n\nSee [Nowhere](Nowhere.md).\n")
	return dir
}

func onTerminal(t *testing.T, args ...string) string {
	t.Helper()
	screen, _, wait := startCLI(t, args...)
	wait()
	return screen()
}

func TestStyledAtATerminal(t *testing.T) {
	dir := styledWiki(t)
	out := onTerminal(t, "sources", "--wiki", dir)
	if !strings.Contains(out, "╭") && !strings.Contains(out, "┌") || !strings.Contains(out, `\x1b`) || strings.Contains(out, "\x1b[2J") {
		t.Errorf("sources: %q", out)
	}
	for _, line := range strings.Split(out, "\n") {
		if w := ansi.StringWidth(strings.TrimRight(line, "\r")); w > 120 {
			t.Errorf("sources line is %d wide: %q", w, line)
		}
	}
	screen, answer, _ := startCLI(t, "lint", "--wiki", dir, "--llm=false")
	answer("problem(s)", "")
	if out := screen(); !strings.Contains(out, "pages/sum-Evil") || !strings.Contains(out, "broken link to Nowhere") || strings.Contains(out, "\x1b[2J") {
		t.Errorf("lint: %q", out)
	}
	t.Setenv("NO_COLOR", "yes")
	if out := onTerminal(t, "sources", "--wiki", dir); strings.Contains(out, "\x1b[3") || !strings.Contains(out, "NAME") {
		t.Errorf("NO_COLOR: %q", out)
	}
}

func TestPlainForAgentsAndPipes(t *testing.T) {
	dir := styledWiki(t)
	t.Setenv("CLICOLOR_FORCE", "1")
	t.Setenv("TTY_FORCE", "1")
	cmd := exec.Command(os.Args[0], "sources", "--wiki", dir)
	cmd.Env = append(os.Environ(), "LOREMD_TEST_AS_CLI=1", "TERM=xterm-256color")
	piped, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("CLAUDECODE", "1")
	for _, out := range []string{string(piped), onTerminal(t, "sources", "--wiki", dir)} {
		if strings.Contains(out, "\x1b") || strings.Contains(out, "│") || !strings.Contains(out, "NAME") {
			t.Errorf("want a plain table: %q", out)
		}
	}
}

func TestPreviewAndApproval(t *testing.T) {
	env(t)
	dir := newWiki(t, "w")
	docs := t.TempDir()
	write(t, filepath.Join(docs, "sub", "a\x1bb.md"), "a\n")
	for i := range 25 {
		write(t, filepath.Join(docs, "sub", fmt.Sprintf("f%02d.md", i)), "a\n")
	}
	for _, args := range [][]string{{"init", "-q"}, {"add", "."}, {"commit", "-qm", "docs"}} {
		git(t, docs, args...)
	}
	add := []string{"add", "git", docs, "--once", "--proposed=false", "--track=false", "--name", "Docs", "--yes", "--wiki", dir}
	screen, answer, wait := startCLI(t, add...)
	answer("Approve this on this machine?", "n\r") // a local repo needs approval
	wait()
	out := screen()
	if !strings.Contains(out, "└── ") || !strings.Contains(out, "sub/") || !strings.Contains(out, "more file(s)") || !strings.Contains(out, `a\x1bb.md`) {
		t.Errorf("preview: %q", out)
	}

	command := "printf '%s' " + strings.Repeat("a  ", 90) + "END"
	screen, answer, wait = startCLI(t, "add", "command", command, "--once", "--proposed=false", "--name", "Cmd", "--yes", "--wiki", dir)
	answer("Approve this on this machine?", "n\r")
	wait()
	shown := ansi.Strip(screen())
	_, box, _ := strings.Cut(shown, "╭")
	box, _, _ = strings.Cut(box, "╰")
	var got strings.Builder
	for _, line := range strings.Split(box, "\n") {
		if _, in, ok := strings.Cut(line, "│ "); ok {
			got.WriteString(in[:strings.LastIndex(in, " │")])
		}
	}
	// The box pads each line, so only the spaces between characters can differ.
	if strings.ReplaceAll(got.String(), " ", "") != strings.ReplaceAll(command, " ", "") {
		t.Errorf("approval box shows %q", got.String())
	}
}

func TestCommitMarksChanges(t *testing.T) {
	env(t)
	dir := newWiki(t, "w")
	write(t, filepath.Join(dir, "pages", "sum-A.md"), "---\nkind: summary\nsource_kind: command\ntarget: true\ninterval: once\n---\n")
	if out := ansi.Strip(onTerminal(t, "commit", "--wiki", dir)); !strings.Contains(out, "+ created [[sum-A") && !strings.Contains(out, "+ created sum-A") {
		t.Errorf("commit: %q", out)
	}
}
