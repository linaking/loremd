//go:build linux || darwin

package cli_test

import (
	"bytes"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/creack/pty"
)

// TestAddAtSilentTerminal runs an interactive add at a terminal that answers
// no queries. bubbletea v1 sent an OSC 11 background-color query on start,
// which stalls such a terminal and swallows the keys typed meanwhile (#15).
func TestAddAtSilentTerminal(t *testing.T) {
	env(t)
	dir := newWiki(t, "w")
	up := upstream(t, "payments", map[string]string{"README.md": "hello\n"})

	cmd := exec.Command(os.Args[0], "add", "--wiki", dir)
	cmd.Env = append(os.Environ(), "LOREMD_TEST_AS_CLI=1", "TERM=xterm-256color")
	tty, err := pty.StartWithSize(cmd, &pty.Winsize{Rows: 40, Cols: 120})
	if err != nil {
		t.Fatal(err)
	}
	defer tty.Close()
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	defer cmd.Process.Kill()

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
	screen := func() string { mu.Lock(); defer mu.Unlock(); return out.String() }

	// Type each answer only once its prompt is on screen: on fixed delays an
	// extra Enter can land on the confirm and pick its default, No.
	seen := 0
	answer := func(title, keys string) {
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

	answer("Source kind", "\r")
	if s := screen(); strings.Contains(s, "\x1b[6n") {
		t.Errorf("cursor position query (ESC [ 6 n) before the first prompt:\n%q", s)
	}
	answer("Target", up+"\r")
	answer("Pull again every", "\r")
	answer("proposed change", "\r")
	answer(`Add it as "`, "y\r")

	select {
	case err := <-done:
		if err != nil {
			t.Errorf("add exited with %v; output:\n%q", err, screen())
		}
	case <-time.After(10 * time.Second):
		t.Fatalf("add didn't exit within 10s; output:\n%q", screen())
	}
	if s := screen(); strings.Contains(s, "\x1b]11;?") {
		t.Errorf("background-color query (OSC 11) sent:\n%q", s)
	}
	if log := git(t, dir, "log", "-1", "--format=%s"); !strings.HasPrefix(log, "add | ") {
		t.Errorf("last commit = %q, want add | <name>; output:\n%q", log, screen())
	}
}
