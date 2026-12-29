//go:build linux || darwin

package cli_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPullSaysWhatToPull(t *testing.T) {
	env(t)
	dir := newWiki(t, "w")
	up := upstream(t, "payments", map[string]string{"a.md": "a\n"})
	mustRun(t, "add", "git", remote(up), "--name", "one", "--wiki", dir, "--once", "--yes")

	// No terminal.
	for want, args := range map[string][]string{
		"loremd pull --due, or loremd pull <source>": {"pull"},
		"--pending needs --due or a source":          {"pull", "--pending"},
		"--due or a source, not both":                {"pull", "--due", "sum-one"},
		"[deliver due]":                              {"pull", "--due", "--deliver"},
		"missing the source":                         {"pull", "--deliver"},
	} {
		if _, err := run(t, append(args, "--wiki", dir)...); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v: %v, want %q", args, err, want)
		}
	}

	// A person picks. The source isn't due, so only naming it reaches it.
	_, answer, wait := startCLI(t, "pull", "--wiki", dir)
	answer("Pull what?", "\r")
	answer("Nothing is due.", "")
	wait()
	_, answer, wait = startCLI(t, "pull", "--wiki", dir)
	answer("Pull what?", down+"\r")
	answer("Which source?", "\r")
	answer("Pulling sum-one", "") // "Pulled" or "Nothing new": the date can change under the test
	wait()

	// An agent with a terminal is asked nothing.
	t.Setenv("CLAUDECODE", "1")
	for want, args := range map[string][]string{
		"say what to pull":                  {"pull"},
		"--pending needs --due or a source": {"pull", "--pending"},
		"an agent is never prompted":        {"pull", "--deliver"},
	} {
		screen, answer, _ := startCLI(t, append(args, "--wiki", dir)...)
		answer(want, "")
		if s := screen(); strings.Contains(s, "Pull what?") || strings.Contains(s, "Which source?") {
			t.Errorf("%v prompted:\n%s", args, s)
		}
	}
}

// TestPullMarksAFailedSource: the app shows the mark, so it goes once a pull works.
func TestPullMarksAFailedSource(t *testing.T) {
	env(t)
	dir := newWiki(t, "w")
	up := upstream(t, "payments", map[string]string{"a.md": "a\n"})
	mustRun(t, "add", "git", remote(up), "--name", "one", "--wiki", dir, "--once", "--yes")
	mark := filepath.Join(dir, ".loremd", "failed", "sum-one")

	if err := os.Rename(up, up+"-gone"); err != nil {
		t.Fatal(err)
	}
	if _, err := run(t, "pull", "sum-one", "--wiki", dir); err == nil {
		t.Fatal("pulled a source that's gone")
	}
	if _, err := os.Stat(mark); err != nil {
		t.Errorf("no mark after a failed pull: %v", err)
	}
	if err := os.Rename(up+"-gone", up); err != nil {
		t.Fatal(err)
	}
	mustRun(t, "pull", "sum-one", "--wiki", dir)
	if _, err := os.Stat(mark); !os.IsNotExist(err) {
		t.Errorf("mark left after a pull that worked: %v", err)
	}
}
