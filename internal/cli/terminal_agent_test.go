//go:build linux || darwin

package cli_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// deliverScript plays an agent that makes both rounds of the fixture's calls for source.
func deliverScript(source string) string {
	deliver := " | LOREMD_TEST_AS_CLI=1 '" + os.Args[0] + "' pull --deliver " + source + " --wiki \"$LOREMD_WIKI\" || exit 1\n"
	return `echo '{"results":[{"tool":"mcp__docs__search","arguments":{"query":"q"},"result":[{"id":"doc","version":1}]}]}'` + deliver +
		`echo '{"results":[{"tool":"mcp__docs__read","arguments":{"id":"doc"},"result":"text"}],"state":[{"id":"doc","version":1}]}'` + deliver
}

// barePath makes PATH hold only what loremd and the test agents need, so a real
// claude on this machine is never found. It returns the folder.
func barePath(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, tool := range []string{"git", "sh", "cat"} {
		path, err := exec.LookPath(tool)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(path, filepath.Join(dir, tool)); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	return dir
}

func savedConfig(t *testing.T) string {
	t.Helper()
	return read(t, filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "loremd", "config.toml"))
}

func TestPullAndAddUseTheConfiguredAgent(t *testing.T) {
	env(t)
	barePath(t)
	installFixture(t)
	dir := newWiki(t, "w")

	doc := useAgent(t, "pwd > \"$doc.pwd\"\n"+deliverScript("sum-one"))
	screen, _, wait := startCLI(t, "add", "fixture", "q", "--name", "one", "--wiki", dir, "--once", "--proposed=false", "--yes")
	wait()
	if got := inHead(t, dir, "raw"); got != "raw/sum-one/doc.md\n" || !strings.Contains(screen(), "Added sum-one and pulled it") {
		t.Fatalf("add committed %q; output:\n%s", got, screen())
	}
	if d := read(t, doc); !strings.Contains(d, "# Instructions: pull") || !strings.Contains(d, `"source": "sum-one"`) || strings.Contains(d, "{{") {
		t.Errorf("the agent got:\n%s", d)
	}
	if strings.HasPrefix(read(t, doc+".pwd"), dir) {
		t.Error("the agent started in the wiki")
	}
	clean(t, dir)

	// The same day, a second pull changes nothing in the wiki, but the source is still done.
	before := commitCount(t, dir)
	screen, _, wait = startCLI(t, "pull", "sum-one", "--wiki", dir)
	wait()
	if s := screen(); !strings.Contains(s, "The agent pulled sum-one") || strings.Contains(s, "needs the agent") || commitCount(t, dir) != before {
		t.Errorf("unchanged pull:\n%s", s)
	}
	if left, _ := filepath.Glob(filepath.Join(os.Getenv("XDG_CACHE_HOME"), "loremd", "agent", "pull-*")); len(left) > 0 {
		t.Errorf("results left behind: %v", left)
	}

	// A failing agent, then one that couldn't use the tools: both leave the source waiting.
	useAgent(t, "exit 3")
	_, answer, _ := startCLI(t, "pull", "sum-one", "--wiki", dir)
	answer("1 source needs the agent", "")
	answer("exit status 3", "")
	useAgent(t, "echo not allowed")
	_, answer, _ = startCLI(t, "pull", "sum-one", "--wiki", dir)
	answer("1 source needs the agent", "")
	answer("mcp__docs__search", "")
	clean(t, dir)
}

func TestDetectedAgentIsConfirmedOnceAndSaved(t *testing.T) {
	env(t)
	bin := barePath(t)
	installFixture(t)
	dir := newWiki(t, "w")
	mustRun(t, "add", "fixture", "q", "--name", "one", "--wiki", dir, "--once", "--yes")
	write(t, filepath.Join(bin, "claude"), "#!/bin/sh\ncat >/dev/null\n"+deliverScript("sum-one"))
	if err := os.Chmod(filepath.Join(bin, "claude"), 0o755); err != nil {
		t.Fatal(err)
	}

	// Declining leaves the source waiting and saves nothing.
	screen, answer, wait := startCLI(t, "pull", "--due", "--wiki", dir)
	answer("Use this command", "n")
	wait()
	if !strings.Contains(screen(), "1 source needs the agent") || strings.Contains(savedConfig(t), "claude") {
		t.Errorf("declined:\n%s", screen())
	}

	_, answer, wait = startCLI(t, "pull", "--due", "--wiki", dir)
	answer("--permission-mode acceptEdits", "") // the exact command is shown first
	answer("Use this command", "y")
	wait()
	if got := inHead(t, dir, "raw"); got != "raw/sum-one/doc.md\n" || !strings.Contains(savedConfig(t), "claude -p") {
		t.Errorf("committed %q; config:\n%s", got, savedConfig(t))
	}
	screen, _, wait = startCLI(t, "pull", "sum-one", "--wiki", dir)
	wait()
	if strings.Contains(screen(), "Use this command") {
		t.Error("asked again after saving")
	}
}

func TestPromptedAgentIsSavedForEveryCommand(t *testing.T) {
	env(t)
	barePath(t)
	dir := ledgerWiki(t)
	script := filepath.Join(t.TempDir(), "agent.sh")
	write(t, script, "cat >/dev/null; echo from the agent\n")
	config := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "loremd", "config.toml")
	without := read(t, config)

	// Nothing is pending, so ingest needs no agent and must not ask for one.
	screen, _, wait := startCLI(t, "ingest", "--wiki", dir)
	wait()
	if !strings.Contains(screen(), "Nothing is pending.") {
		t.Errorf("ingest:\n%s", screen())
	}

	for _, args := range [][]string{{"query", "Why?"}, {"lint", "--llm"}} {
		write(t, config, without)
		screen, answer, wait := startCLI(t, append(args, "--wiki", dir)...)
		answer("Agent command", "\r") // empty: print mode, as before
		wait()
		if !strings.Contains(screen(), "# Instructions: ") {
			t.Errorf("%v, declined:\n%s", args, screen())
		}
		screen, answer, wait = startCLI(t, append(args, "--wiki", dir)...)
		answer("Agent command", "sh "+script+"\r")
		wait()
		if !strings.Contains(screen(), "from the agent") || !strings.Contains(savedConfig(t), script) {
			t.Errorf("%v:\n%s", args, screen())
		}
	}

	git(t, dir, "config", "user.name", "Ada Lovelace")
	git(t, dir, "config", "user.email", "ada@example.com")
	// state and ingest open a session, which this idle agent leaves open.
	addSource(t, dir, "New", map[string]string{"n.md": "new\n"})
	for _, args := range [][]string{{"state", "It rains."}, {"ingest"}} {
		write(t, config, without)
		_, answer, _ := startCLI(t, append(args, "--wiki", dir)...)
		answer("Agent command", "sh "+script+"\r")
		answer("the agent changed nothing", "")
		mustRun(t, "commit", "--abort", "--wiki", dir)
	}
}

func TestNoAgentIsStartedByAnAgentOrWithoutATerminal(t *testing.T) {
	env(t)
	barePath(t)
	installFixture(t)
	dir := newWiki(t, "w")
	doc := useAgent(t, deliverScript("sum-one"))

	// Without a terminal, add and pull report, even with an agent configured.
	for _, args := range [][]string{{"add", "fixture", "q", "--name", "one", "--once", "--yes"}, {"pull", "--due"}} {
		if out := mustRun(t, append(args, "--wiki", dir)...); !strings.Contains(out, "1 source needs the agent") {
			t.Errorf("%v:\n%s", args, out)
		}
	}
	// An agent gets print mode, at a terminal or not.
	for _, name := range []string{"LOREMD_AGENT", "CLAUDECODE"} {
		t.Setenv(name, "1")
		if out := mustRun(t, "query", "Why?", "--wiki", dir); !strings.Contains(out, "# Instructions: query") {
			t.Errorf("%s: query:\n%s", name, out)
		}
		screen, _, wait := startCLI(t, "pull", "--due", "--wiki", dir)
		wait()
		if !strings.Contains(screen(), "1 source needs the agent") {
			t.Errorf("%s: pull:\n%s", name, screen())
		}
		t.Setenv(name, "")
	}
	// --pending and --print never prompt, even at a terminal with nothing configured.
	if err := os.Remove(filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "loremd", "config.toml")); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"pull", "--pending", "--due"}, {"query", "Why?", "--print"}} {
		screen, _, wait := startCLI(t, append(args, "--wiki", dir)...)
		wait()
		if strings.Contains(screen(), "none is configured") {
			t.Errorf("%v prompted:\n%s", args, screen())
		}
	}
	if exists(doc) {
		t.Error("the agent ran")
	}
}
