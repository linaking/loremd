//go:build linux || darwin

package cli_test

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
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
	answer("Page title", "\r")
	answer("Add it?", "y\r")
	answer("pulled it into", "q")
	wait()

	if s := screen(); strings.Contains(s, "\x1b]11;?") {
		t.Errorf("background-color query (OSC 11) sent:\n%q", s)
	}
	if log := git(t, dir, "log", "-1", "--format=%s"); !strings.HasPrefix(log, "add | ") {
		t.Errorf("last commit = %q, want add | <name>; output:\n%q", log, screen())
	}
}

// TestAppOpensOnlyForAPerson runs loremd with no arguments at a terminal. An
// agent's terminal, a screen reader and a dumb one get the help instead.
func TestAppOpensOnlyForAPerson(t *testing.T) {
	env(t)
	t.Setenv("CLAUDECODE", "")
	t.Setenv("LOREMD_AGENT", "")
	t.Setenv("ACCESSIBLE", "")
	dir := newWiki(t, "w")

	screen, answer, wait := startCLI(t, "--wiki", dir)
	answer("Pick a page", "q")
	wait()
	if strings.Contains(screen(), "Usage:") {
		t.Errorf("printed help instead of opening the app:\n%q", screen())
	}

	for _, v := range []string{"CLAUDECODE", "LOREMD_AGENT", "ACCESSIBLE"} {
		t.Setenv(v, "1")
		screen, _, wait := startCLI(t, "--wiki", dir)
		wait()
		if s := screen(); !strings.Contains(s, "Usage:") || strings.Contains(s, "Pick a page") {
			t.Errorf("with %s set:\n%q", v, s)
		}
		t.Setenv(v, "")
	}
	if out := mustRun(t, "--wiki", dir); !strings.Contains(out, "Usage:") {
		t.Errorf("through a pipe: %q", out)
	}
}

// TestAddSaysWhyANameWontDo types an invalid name, then a taken one, at the
// summary page name prompt, and checks each gets its own reason (#39).
func TestAddSaysWhyANameWontDo(t *testing.T) {
	env(t)
	t.Setenv("LOREMD_AGENT", "1") // the source needs an agent, and this test isn't about asking for one
	installFixture(t)
	dir := newWiki(t, "w")
	write(t, filepath.Join(dir, "pages", "sum-taken.md"), "---\nkind: summary\n---\n")

	const clear = "\x15" // Ctrl+U clears the suggested name
	screen, answer, wait := startCLI(t, "add", "fixture", "a/b", "--wiki", dir, "--once", "--proposed=false", "--yes")
	answer(`can't be a page name`, clear+"x:y\r")
	answer(`"x:y" can't be a page name`, clear+"taken\r")
	answer(`"sum-taken" is taken. Try another`, clear+"fresh\r")
	wait()
	if strings.Contains(screen(), `"a/b" is taken`) {
		t.Errorf("an invalid title was reported as taken:\n%q", screen())
	}
	if _, err := os.Stat(filepath.Join(dir, "pages", "sum-fresh.md")); err != nil {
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
		{[]string{"add", "git", remote(up), "--name", "RFC", "--once", "--proposed=false", "--yes"}, "sum-RFC", "pages/sum-fresh.md"},
		{[]string{"file", id, "--name", "Ledger", "--kind", "entity"}, "ent-Ledger", "pages/ent-fresh.md"},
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

const (
	down     = "\x1b[B"
	shiftTab = "\x1b[Z"
)

// TestAddGoesBack picks the wrong source kind, goes back from the target to change it,
// then goes back from the last question to change the interval.
func TestAddGoesBack(t *testing.T) {
	env(t)
	dir := newWiki(t, "w")
	up := upstream(t, "payments", map[string]string{"README.md": "hello\n"})

	screen, answer, wait := startCLI(t, "add", "--wiki", dir, "--yes")
	answer("Source kind", down+"\r")
	answer("A shell command", shiftTab)
	answer("Source kind", "\x1b[A\r") // up, back to git
	answer("A folder, file or glob in a git repo", remote(up)+"\r")
	answer("Pull again every", "\x15soon\r")
	answer(`isn't "once"`, "\x154w\r") // a wrong interval is asked for again
	answer("proposed change", shiftTab)
	answer("Pull again every", "\x152w\r")
	answer("proposed change", "\r")
	wait()

	if out := mustRun(t, "sources", "--wiki", dir); !strings.Contains(out, " git ") || !strings.Contains(out, " 2w ") {
		t.Errorf("sources:\n%s\noutput:\n%q", out, screen())
	}
}

// TestAddDropsTheBranchOfAnEarlierTarget types a branch for a checkout, then goes back
// and changes the target to a URL, which has no branch to track.
func TestAddDropsTheBranchOfAnEarlierTarget(t *testing.T) {
	env(t)
	dir := newWiki(t, "w")
	up := upstream(t, "payments", map[string]string{"README.md": "hello\n"})

	screen, answer, wait := startCLI(t, "add", "git", "--wiki", dir, "--proposed=false", "--yes")
	answer("Target", up+"\r")
	answer("Branch of its origin", "dev\r")
	answer("Pull again every", shiftTab)
	answer("Branch of its origin", shiftTab)
	answer("Target", "\x15"+remote(up)+"\r")
	answer("Pull again every", "\r")
	wait()

	if out := mustRun(t, "sources", "--wiki", dir); !strings.Contains(out, remote(up)+" ") {
		t.Errorf("sources:\n%s\noutput:\n%q", out, screen())
	}
}

// TestTodoPickerMarksDone picks the second todo, then nothing, then both at a terminal.
func TestTodoPickerMarksDone(t *testing.T) {
	env(t)
	dir := todoWiki(t)

	_, answer, wait := startCLI(t, "todo", "--wiki", dir)
	answer("Mark todos done", down+"x\r")
	wait()
	if out := mustRun(t, "todo", "--wiki", dir); out != "pages/ent-Ledger.md:7: Pull the docs for settlement\n" {
		t.Errorf("todo after the picker:\n%s", out)
	}

	before := commitCount(t, dir)
	_, answer, wait = startCLI(t, "todo", "--wiki", dir)
	answer("Mark todos done", "\r")
	answer("No todos picked", "")
	wait()
	if commitCount(t, dir) != before {
		t.Error("picking nothing committed")
	}
}

func TestTodoDonePromptsForTheTodo(t *testing.T) {
	env(t)
	dir := todoWiki(t)

	_, answer, wait := startCLI(t, "todo", "done", "--wiki", dir)
	answer("Mark todos done", "x\r")
	wait()
	if out := mustRun(t, "todo", "--wiki", dir); strings.Contains(out, "ent-Ledger.md:7") || !strings.Contains(out, "ent-Payments.md:9") {
		t.Errorf("todo after the picker:\n%s", out)
	}
}

// TestSourcesEditPromptsForTheChange changes each thing in turn, once through plain-text prompts.
func TestSourcesEditPromptsForTheChange(t *testing.T) {
	env(t)
	dir := newWiki(t, "w")
	up := upstream(t, "payments", map[string]string{"a.md": "a\n"})
	_, answer, wait := startCLI(t, "sources", "edit", "--wiki", dir)
	answer("No sources.", "q")
	wait()
	mustRun(t, "add", "git", remote(up), "--wiki", dir, "--once", "--proposed", "--yes", "--name", "RFC")
	page := filepath.Join(dir, "pages", "sum-RFC.md")
	check := func(want string) {
		t.Helper()
		wait()
		if got := read(t, page); !strings.Contains(got, want) {
			t.Errorf("edited page missing %q:\n%s", want, got)
		}
		if s := git(t, dir, "status", "--porcelain"); s != "" {
			t.Errorf("edit didn't commit:\n%s", s)
		}
	}

	_, answer, wait = startCLI(t, "sources", "edit", "--wiki", dir)
	answer("sum-RFC", "e")
	answer("What do you want to change?", "\r")
	answer("Pull again every", "\x154w\r")
	answer("edited sum-RFC", "q")
	check("interval: 4w\n")

	_, answer, wait = startCLI(t, "sources", "edit", "sum-RFC", "--wiki", dir)
	answer("What do you want to change?", down+"\r")
	answer("Target", "//a.md\r") // added to the current target
	answer("edited sum-RFC", "q")
	check("target: " + remote(up) + "//a.md\n")

	t.Setenv("ACCESSIBLE", "1")
	_, answer, wait = startCLI(t, "sources", "edit", "sum-RFC", "--wiki", dir)
	answer("Mark it shipped", "")
	answer("Enter a number between", "3\n")
	check("proposed: false\n")
}

func TestRenamePromptsForThePageAndTitle(t *testing.T) {
	env(t)
	dir := newWiki(t, "w")
	write(t, filepath.Join(dir, "pages", "ent-Ledger.md"), "---\nkind: entity\n---\n")
	git(t, dir, "add", "--all")
	git(t, dir, "commit", "-qm", "page")
	_, answer, wait := startCLI(t, "rename", "ent-Ledger", "--wiki", dir)
	answer("New title", "Books\r")
	answer("renamed ent-Ledger", "q")
	wait()
	if inHead(t, dir, "pages/ent-Books.md") == "" {
		t.Error("the page wasn't renamed")
	}
}

// TestDeliverPromptsForTheSource pastes the results after picking the source.
func TestDeliverPromptsForTheSource(t *testing.T) {
	env(t)
	installFixture(t)
	dir := newWiki(t, "w")
	mustRun(t, "add", "fixture", "q", "--wiki", dir, "--once", "--yes")

	_, answer, wait := startCLI(t, "pull", "--deliver", "--wiki", dir)
	answer("Which source?", "\r")
	answer("Paste the results", `{"results":[{"tool":"mcp__docs__search","arguments":{"query":"q"},"result":[{"id":"doc","version":1}]}]}`+"\n\x04")
	answer("mcp__docs__read", "") // the next round of calls
	wait()
}

func TestTodoMarksSeveralDoneInOneCommit(t *testing.T) {
	env(t)
	dir := todoWiki(t)

	_, answer, wait := startCLI(t, "todo", "--wiki", dir)
	answer("Mark todos done", "x"+down+"x\r")
	wait()
	if out := mustRun(t, "todo", "--wiki", dir); out != "No open todos.\n" {
		t.Errorf("todo after the picker:\n%s", out)
	}
	if commitCount(t, dir) != "3" || git(t, dir, "status", "--porcelain") != "" {
		t.Errorf("want 3 commits and a clean tree, got %s", commitCount(t, dir))
	}
	if log := read(t, filepath.Join(dir, "log.md")); !strings.Contains(log, "done: Pull the docs for settlement; Conflict: ") {
		t.Errorf("log.md:\n%s", log)
	}
}

// TestPickerScrollsAndFilters picks from more wikis than a picker shows at once.
func TestPickerScrollsAndFilters(t *testing.T) {
	env(t)
	for i := range 20 {
		newWiki(t, fmt.Sprintf("wiki%02d", i))
	}
	screen, answer, wait := startCLI(t, "wiki", "default")
	answer("Default wiki", "")
	answer("filter", "") // the key to filter with is on screen
	if s := screen(); !strings.Contains(s, "wiki05") || strings.Contains(s, "wiki15") {
		t.Errorf("want the first few wikis only:\n%q", s)
	}
	answer("", "/17")
	answer("17", "\r")
	answer("Default wiki is now wiki17", "")
	wait()
}

func TestStateTakesSeveralLines(t *testing.T) {
	env(t)
	t.Setenv("LOREMD_AGENT", "1") // print mode, which shows the claim
	dir := newWiki(t, "w")
	git(t, dir, "config", "user.name", "Ada Lovelace")
	git(t, dir, "config", "user.email", "ada@example.com")

	screen, answer, wait := startCLI(t, "state", "--wiki", dir)
	answer("What do you know?", "It rains.\nIt pours.\r") // \n is Ctrl+J
	answer("# Stated claim", "")
	wait()
	if !strings.Contains(screen(), "It rains.\r\nIt pours.\r\n") {
		t.Errorf("output:\n%q", screen())
	}
}

// TestAccessiblePrompts answers plain-text prompts, one line each.
func TestAccessiblePrompts(t *testing.T) {
	env(t)
	t.Setenv("ACCESSIBLE", "1")
	dir := todoWiki(t)
	up := upstream(t, "payments", map[string]string{"README.md": "hello\n"})

	screen, answer, wait := startCLI(t, "add", "--wiki", dir)
	answer("Enter a number between", "1\n")
	answer("Target: A folder, file or glob in a git repo", remote(up)+"\n")
	answer("[once]", "\n") // the default is shown, and taken
	answer("proposed change", "n\n")
	answer("Page title", "\n")
	answer(`Add it as "`, "y\n")
	wait()
	if s := screen(); strings.Contains(s, "Branch of its origin") || strings.Contains(s, "\x1b[?25l") {
		t.Errorf("asked a hidden question, or drew a form:\n%q", s)
	}
	if out := mustRun(t, "sources", "--wiki", dir); !strings.Contains(out, " once ") {
		t.Errorf("sources:\n%s", out)
	}

	_, answer, wait = startCLI(t, "todo", "--wiki", dir)
	answer("Enter a number between", "1\n")
	answer("Enter a number between", "2\n")
	answer("Enter a number between", "0\n")
	wait()
	if out := mustRun(t, "todo", "--wiki", dir); out != "No open todos.\n" {
		t.Errorf("todo:\n%s", out)
	}

	// Ctrl+C and Ctrl+D remove nothing and release the lock.
	for _, key := range []string{"\x03", "\x04"} {
		_, answer, _ = startCLI(t, "sources", "remove", "--wiki", dir)
		answer("Which source?", "")
		answer("1:", key)
		answer("user aborted", "")
		mustRun(t, "commit", "--wiki", dir)
		if out := mustRun(t, "sources", "--wiki", dir); !strings.Contains(out, "sum-") {
			t.Errorf("%q removed the source:\n%s", key, out)
		}
	}
}

// TestQueryOffersToFile answers yes, then no, to filing at a terminal.
func TestQueryOffersToFile(t *testing.T) {
	env(t)
	dir := ledgerWiki(t)
	useAgent(t, "cat <<'EOF'\n"+ledgerAnswer+"\nEOF")

	screen, answer, wait := startCLI(t, "query", "How often?", "--wiki", dir)
	answer("File this answer", "y")
	answer("Page kind", "\r") // synthesis is preselected
	answer("Page title", "\r")
	wait()
	shown := ansi.Strip(screen())
	if i, j := strings.Index(shown, "They post daily.¹"), strings.Index(shown, "File this answer"); i < 0 || i > j || !strings.Contains(shown, "Citations") {
		t.Errorf("the answer isn't shown rendered before the question:\n%q", screen())
	}
	if !strings.Contains(read(t, filepath.Join(dir, "pages", "syn-How often.md")), ledgerAnswer) {
		t.Error("not filed")
	}
	before := commitCount(t, dir)

	screen, answer, wait = startCLI(t, "query", "How often now?", "--wiki", dir)
	answer("File this answer", "n")
	wait()
	if commitCount(t, dir) != before || !strings.Contains(screen(), "loremd file ") {
		t.Errorf("No filed it, or doesn't say how to file it later:\n%q", screen())
	}

	t.Setenv("NO_COLOR", "yes")
	screen, answer, wait = startCLI(t, "query", "And now?", "--wiki", dir)
	answer("File this answer", "n")
	wait()
	// The prompt after it has its own styling.
	shown, _, _ = strings.Cut(screen(), "\x1b[?2026$p") // where the prompt starts
	if strings.Contains(shown, "\x1b[3") || !strings.Contains(ansi.Strip(shown), "daily.¹") {
		t.Errorf("NO_COLOR: %q", shown)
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
	// The reader may still be draining the terminal after loremd exits. A table
	// at a terminal wraps paths, so look for what isn't one.
	for range 100 {
		if strings.Contains(screen(), "shadowed by built-in") && strings.Contains(screen(), "┘") {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if got := screen(); !strings.Contains(got, "rejected: exited with an error") || strings.Contains(got, "s3cret") {
		t.Errorf("at a terminal:\n%q", got)
	}
}
