//go:build linux || darwin

package cli_test

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

const spinning = "Running the agent ("

func TestSpinnerWhileTheAgentRuns(t *testing.T) {
	env(t)
	dir := ledgerWiki(t)
	useAgent(t, "echo noi''se >&2; sleep 0.3; echo Daily.")
	for _, args := range [][]string{{"query", "How often?"}, {"lint", "--llm"}} {
		screen, answer, wait := startCLI(t, append(args, "--wiki", dir)...)
		answer("Daily.", "")
		wait()
		if s := screen(); !strings.Contains(s, spinning+"0s)") || !strings.Contains(s, "\r\x1b[K") || strings.Contains(s, "noise") || strings.Contains(s, "\x1b[?25l") {
			t.Errorf("%v: %q", args, s)
		}
	}
}

// The agent's stderr is shown when it fails, answers nothing, or with --debug.
func TestSpinnerKeepsStderr(t *testing.T) {
	env(t)
	dir := ledgerWiki(t)
	for _, tc := range []struct{ script, flag, then string }{
		{"echo noi''se >&2; exit 1", "--debug=false", "the agent command failed"},
		{"echo noi''se >&2", "--debug=false", "the agent gave no answer"},
		{"echo noi''se >&2; echo Daily.", "--debug", "Daily."},
	} {
		useAgent(t, tc.script)
		screen, answer, _ := startCLI(t, "query", "How often?", "--wiki", dir, tc.flag)
		answer(tc.then, "")
		if s := screen(); !strings.Contains(s, "noise") || (tc.flag == "--debug" && strings.Contains(s, spinning)) {
			t.Errorf("%q %s: %q", tc.script, tc.flag, s)
		}
	}
}

func TestNoSpinnerForAScreenReaderOrAPipe(t *testing.T) {
	env(t)
	dir := ledgerWiki(t)
	useAgent(t, "echo Daily.")
	piped := mustRun(t, "query", "How often?", "--wiki", dir)

	t.Setenv("ACCESSIBLE", "1")
	screen, answer, wait := startCLI(t, "query", "How often?", "--wiki", dir)
	answer("Daily.", "")
	wait()

	for _, out := range []string{piped, screen()} {
		if !strings.Contains(out, "This can take a few minutes.") || strings.Contains(out, spinning) || strings.Contains(out, "\x1b") {
			t.Errorf("want the plain line only: %q", out)
		}
	}
}

func TestSpinnerDoesNotWaitForWhatTheAgentLeftRunning(t *testing.T) {
	env(t)
	dir := ledgerWiki(t)
	useAgent(t, "sleep 30 & echo Daily.")
	_, answer, wait := startCLI(t, "query", "How often?", "--wiki", dir)
	answer("Daily.", "")
	wait()
}

func TestCtrlCStopsTheAgent(t *testing.T) {
	env(t)
	dir := ledgerWiki(t)
	pidFile := filepath.Join(t.TempDir(), "pid")
	useAgent(t, "echo $$ > '"+pidFile+"'; exec sleep 30")
	_, answer, _ := startCLI(t, "query", "How often?", "--wiki", dir)
	var pid int
	for deadline := time.Now().Add(10 * time.Second); pid == 0; time.Sleep(20 * time.Millisecond) {
		b, _ := os.ReadFile(pidFile)
		pid, _ = strconv.Atoi(strings.TrimSpace(string(b)))
		if time.Now().After(deadline) {
			t.Fatal("the agent didn't start")
		}
	}
	answer(spinning, "\x03")
	for deadline := time.Now().Add(10 * time.Second); syscall.Kill(pid, 0) == nil; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the agent is still running")
		}
	}
}

func TestPullNamesEachSourceAtATerminal(t *testing.T) {
	env(t)
	dir := newWiki(t, "w")
	up := upstream(t, "payments", map[string]string{"a.md": "a\n"})
	mustRun(t, "add", "git", remote(up), "--wiki", dir, "--once", "--proposed=false", "--yes", "--name", "RFC")

	const line = "Pulling sum-RFC"
	if out := mustRun(t, "pull", "sum-RFC", "--wiki", dir); strings.Contains(out, line) {
		t.Errorf("piped: %q", out)
	}
	if out := onTerminal(t, "pull", "sum-RFC", "--wiki", dir); !strings.Contains(out, line) {
		t.Errorf("terminal: %q", out)
	}
	t.Setenv("CLAUDECODE", "1")
	if out := onTerminal(t, "pull", "sum-RFC", "--wiki", dir); strings.Contains(out, line) || strings.Contains(out, "\x1b") {
		t.Errorf("agent: %q", out)
	}
}
