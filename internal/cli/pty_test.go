//go:build linux || darwin

package cli_test

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/creack/pty"
)

// startCLI runs loremd with args under a pseudo-terminal. answer types keys
// once title is on screen; wait fails the test unless loremd exits cleanly.
func startCLI(t *testing.T, args ...string) (screen func() string, answer func(title, keys string), wait func()) {
	t.Helper()
	cmd := exec.Command(os.Args[0], args...)
	cmd.Env = append(os.Environ(), "LOREMD_TEST_AS_CLI=1", "TERM=xterm-256color")
	tty, err := pty.StartWithSize(cmd, &pty.Winsize{Rows: 40, Cols: 120})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { tty.Close() })
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	t.Cleanup(func() { cmd.Process.Kill() })

	var mu sync.Mutex
	var out bytes.Buffer
	go func() {
		buf := make([]byte, 4096)
		for {
			n, err := tty.Read(buf)
			mu.Lock()
			out.Write(buf[:n])
			mu.Unlock()
			if err != nil {
				return
			}
		}
	}()
	screen = func() string { mu.Lock(); defer mu.Unlock(); return out.String() }

	// Type each answer only once its prompt is on screen: on fixed delays an
	// extra Enter can land on the confirm and pick its default, No.
	seen := 0
	answer = func(title, keys string) {
		t.Helper()
		for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
			s := screen()
			if i := strings.Index(s[seen:], title); i >= 0 {
				seen += i + len(title)
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("no %q prompt within 10s; output:\n%q", title, s)
			}
		}
		time.Sleep(150 * time.Millisecond) // let the form start reading before typing
		if _, err := tty.WriteString(keys); err != nil {
			t.Fatal(err)
		}
	}

	wait = func() {
		t.Helper()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("loremd exited with %v; output:\n%q", err, screen())
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("loremd didn't exit within 10s; output:\n%q", screen())
		}
	}
	return screen, answer, wait
}

// TestAddAtSilentTerminal runs an interactive add at a terminal that answers
// no queries. bubbletea v1 sent an OSC 11 background-color query on start,
// which stalls such a terminal and swallows the keys typed meanwhile (#15).
func TestAddAtSilentTerminal(t *testing.T) {
	env(t)
	dir := newWiki(t, "w")
	up := upstream(t, "payments", map[string]string{"README.md": "hello\n"})

	screen, answer, wait := startCLI(t, "add", "--wiki", dir)
	answer("Source kind", "\r")
	if s := screen(); strings.Contains(s, "\x1b[6n") {
		t.Errorf("cursor position query (ESC [ 6 n) before the first prompt:\n%q", s)
	}
	answer("Target", remote(up)+"\r")
	answer("Pull again every", "\r")
	answer("proposed change", "\r")
	answer(`Add it as "`, "y\r")
	wait()

	if s := screen(); strings.Contains(s, "\x1b]11;?") {
		t.Errorf("background-color query (OSC 11) sent:\n%q", s)
	}
	if log := git(t, dir, "log", "-1", "--format=%s"); !strings.HasPrefix(log, "add | ") {
		t.Errorf("last commit = %q, want add | <name>; output:\n%q", log, screen())
	}
}

// TestAddSaysWhyANameWontDo types an invalid name, then a taken one, at the
// summary page name prompt, and checks each gets its own reason (#39).
func TestAddSaysWhyANameWontDo(t *testing.T) {
	env(t)
	t.Setenv("LOREMD_AGENT", "1") // the source needs an agent, and this test isn't about asking for one
	installFixture(t)
	dir := newWiki(t, "w")
	write(t, filepath.Join(dir, "summary", "sum-taken.md"), "---\nkind: summary\n---\n")

	const clear = "\x15" // Ctrl+U clears the suggested name
	screen, answer, wait := startCLI(t, "add", "fixture", "a/b", "--wiki", dir, "--once", "--proposed=false", "--yes")
	answer(`can't be a page name`, clear+"x:y\r")
	answer(`"x:y" can't be a page name`, clear+"taken\r")
	answer(`"sum-taken" is taken. Try another`, clear+"fresh\r")
	wait()
	if strings.Contains(screen(), `"a/b" is taken`) {
		t.Errorf("an invalid title was reported as taken:\n%q", screen())
	}
	if _, err := os.Stat(filepath.Join(dir, "summary", "sum-fresh.md")); err != nil {
		t.Errorf("summary page not named fresh: %v; output:\n%q", err, screen())
	}
}

// TestTakenNamePromptsForAnother passes add and file a --name that's taken.
func TestTakenNamePromptsForAnother(t *testing.T) {
	env(t)
	dir := ledgerWiki(t)
	useAgent(t, "cat <<'EOF'\n"+ledgerAnswer+"\nEOF")
	mustRun(t, "query", "How often?", "--wiki", dir)
	id := strings.TrimSuffix(filepath.Base(answers(t, dir)[0]), ".md")
	up := upstream(t, "up", map[string]string{"a.md": "a\n"})

	for _, tc := range []struct {
		args        []string
		taken, page string
	}{
		{[]string{"add", "git", remote(up), "--name", "RFC", "--once", "--proposed=false", "--yes"}, "sum-RFC", "summary/sum-fresh.md"},
		{[]string{"file", id, "--name", "Ledger", "--kind", "entity"}, "ent-Ledger", "entity/ent-fresh.md"},
	} {
		_, answer, wait := startCLI(t, append(tc.args, "--wiki", dir)...)
		answer(`"`+tc.taken+`" is taken`, "\r") // the same name again
		answer(`"`+tc.taken+`" is taken`, "\x15fresh\r")
		wait()
		if page := read(t, filepath.Join(dir, tc.page)); !strings.Contains(page, "\n# fresh\n") {
			t.Errorf("%s:\n%s", tc.page, page)
		}
	}
}

// TestTodoPickerMarksDone picks the second todo at a terminal.
func TestTodoPickerMarksDone(t *testing.T) {
	env(t)
	dir := todoWiki(t)

	_, answer, wait := startCLI(t, "todo", "--wiki", dir)
	answer("Mark a todo done", "\x1b[B\r") // down arrow, then Enter
	wait()

	if page := read(t, filepath.Join(dir, "entity", "ent-Payments.md")); !strings.Contains(page, "- [x] Conflict:") {
		t.Errorf("second todo not marked done:\n%s", page)
	}
	if out := mustRun(t, "todo", "--wiki", dir); out != "entity/ent-Ledger.md:7: Pull the docs for settlement\n" {
		t.Errorf("todo after the picker:\n%s", out)
	}
}

// TestQueryOffersToFile answers yes, then no, to filing at a terminal.
func TestQueryOffersToFile(t *testing.T) {
	env(t)
	dir := ledgerWiki(t)
	useAgent(t, "cat <<'EOF'\n"+ledgerAnswer+"\nEOF")

	screen, answer, wait := startCLI(t, "query", "How often?", "--wiki", dir)
	answer("File this answer", "y")
	answer("Page title", "\r")
	wait()
	if i, j := strings.Index(screen(), "They post daily"), strings.Index(screen(), "File this answer"); i < 0 || i > j {
		t.Errorf("the answer isn't shown before the question:\n%q", screen())
	}
	if !strings.Contains(read(t, filepath.Join(dir, "synthesis", "syn-How often.md")), "They post daily") {
		t.Error("not filed")
	}
	before := commitCount(t, dir)

	screen, answer, wait = startCLI(t, "query", "How often now?", "--wiki", dir)
	answer("File this answer", "n")
	wait()
	if commitCount(t, dir) != before || !strings.Contains(screen(), "loremd file ") {
		t.Errorf("No filed it, or doesn't say how to file it later:\n%q", screen())
	}
}

// TestConnectorsSameAtTerminal lists connectors with no wiki, piped and at a terminal.
func TestConnectorsSameAtTerminal(t *testing.T) {
	env(t)
	shConnector(t, "good", "")
	shConnector(t, "git", "")
	dir := t.TempDir()
	bad := filepath.Join(dir, "loremd-connector-bad")
	write(t, bad, "#!/bin/sh\necho s3cret\necho s3cret >&2\nexit 1\n")
	if err := os.Chmod(bad, 0o755); err != nil {
		t.Fatal(err)
	}
	onPath(t, dir)

	cmd := exec.Command(os.Args[0], "connectors")
	cmd.Env = append(os.Environ(), "LOREMD_TEST_AS_CLI=1")
	b, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, b)
	}
	piped := string(b)
	for _, want := range []string{"rejected: exited with an error", "shadowed by built-in", bad} {
		if !strings.Contains(piped, want) {
			t.Errorf("no %q in:\n%s", want, piped)
		}
	}
	if strings.Contains(piped, "s3cret") {
		t.Errorf("a candidate's output leaked:\n%s", piped)
	}

	screen, _, wait := startCLI(t, "connectors")
	wait()
	// The reader may still be draining the terminal after loremd exits.
	var got string
	for range 100 {
		if got = strings.ReplaceAll(screen(), "\r\n", "\n"); got == piped {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Errorf("at a terminal:\n%q\npiped:\n%q", got, piped)
}
