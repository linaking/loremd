package cli

import (
	"bytes"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"charm.land/bubbles/v2/spinner"
	"github.com/linaking/loremd/v2/internal/wiki"
	"github.com/spf13/cobra"
)

// What the agent is told ships in the binary, so it always matches this CLI (ADR 0009).
var (
	//go:embed instructions/rules.md
	rulesDoc string
	//go:embed instructions/ingest.md
	ingestDoc string
	//go:embed instructions/query.md
	queryDoc string
	//go:embed instructions/state.md
	stateDoc string
	//go:embed instructions/lint.md
	lintDoc string
	//go:embed instructions/add-source.md
	addSourceDoc string
	//go:embed instructions/pull.md
	pullDoc string
)

// claudeCommand is the agent command for Claude Code, suggested in the help and
// offered when claude is on PATH.
const claudeCommand = `claude -p --permission-mode acceptEdits --allowedTools "Bash(loremd *)" --add-dir "$LOREMD_WIKI"`

const agentHelp = `

With an agent command in your user config (~/.config/loremd/config.toml), loremd runs
the agent itself. The command is any shell command that reads its instructions on stdin.
It starts outside the wiki, with the wiki's path in $LOREMD_WIKI. For Claude Code:

  [agent]
  command = '` + claudeCommand + `'

Without one, at a terminal, loremd offers to use Claude Code if it's on your PATH, or
else asks for a command, and saves your answer. With --print, when an agent is the
caller, or with no command to use, it prints the same instructions for the calling agent.`

// agentDocument is the one document an operation gives the agent, in both modes:
// the rules, the schema, the input and the operation's instructions.
func agentDocument(w *wiki.Wiki, input, instructions string) (string, error) {
	schema, err := w.Schema()
	if err != nil {
		return "", err
	}
	root := shellQuote(w.Root)
	fill := func(doc string) string { return strings.ReplaceAll(doc, "{{wiki}}", root) }
	return fmt.Sprintf("%s\n%s\n%s\n%s", fill(rulesDoc), schema, input, fill(instructions)), nil
}

func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// calledByAgent reports whether an agent is running loremd: one loremd started
// (runAgent sets LOREMD_AGENT), or any Claude Code session (which sets CLAUDECODE).
func calledByAgent() bool {
	return os.Getenv("LOREMD_AGENT") != "" || os.Getenv("CLAUDECODE") != ""
}

// agentCommand is the agent command to run, or "" for print mode. With none configured,
// it asks the person at the terminal for one and saves it; declining gives "".
// It may wait on that person, so don't hold the wiki's lock.
func agentCommand(cmd *cobra.Command, print bool) (string, error) {
	if print || calledByAgent() {
		return "", nil
	}
	uc, err := wiki.LoadUserConfig()
	if err != nil {
		return "", err
	}
	command := strings.TrimSpace(uc.Agent.Command)
	if command != "" || !interactive() {
		return command, nil
	}
	out := cmd.OutOrStdout()
	if _, err := exec.LookPath("claude"); err == nil {
		fmt.Fprintf(out, "This needs an agent, and none is configured. Claude Code is on your PATH, and loremd would run it with:\n\n  %s\n\n", claudeCommand)
		if ok, err := askConfirm("Use this command from now on?"); err != nil || !ok {
			return "", err
		}
		command = claudeCommand
	} else {
		fmt.Fprintln(out, "This needs an agent, and none is configured. An agent command is any shell command that reads its instructions on stdin.")
		if command, err = askString("Agent command (leave empty to go on without one)", ""); err != nil {
			return "", err
		}
		if command = strings.TrimSpace(command); command == "" {
			return "", nil
		}
	}
	uc.Agent.Command = command
	return command, uc.Save()
}

// agentDir is the folder the agent starts in, created if it's missing.
func agentDir() (string, error) {
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(cache, "loremd", "agent")
	return dir, os.MkdirAll(dir, 0o755)
}

// runAgent pipes doc to the agent command and its answer to out. A caller that collects
// the answer in a strings.Builder has nothing on screen until the agent is done, so a
// person gets a spinner while they wait, and the agent's stderr only if it fails.
//
// It never runs in the wiki: an agent may load settings and hooks from the directory
// it starts in, and a teammate can push those (the reasoning of ADR 0008).
func runAgent(cmd *cobra.Command, w *wiki.Wiki, command, doc string, out io.Writer) error {
	dir, err := agentDir()
	if err != nil {
		return err
	}
	c := exec.Command("sh", "-c", command)
	c.Dir, c.Env = dir, append(os.Environ(), "LOREMD_WIKI="+w.Root, "LOREMD_AGENT=1")
	c.Stdin, c.Stdout, c.Stderr = strings.NewReader(doc), out, cmd.ErrOrStderr()
	answer, collected := out.(*strings.Builder)
	_, person := styled(cmd.ErrOrStderr())
	// --debug passes stderr through live, and a screen reader is better off without animation.
	debug, _ := cmd.Flags().GetBool("debug")
	var held bytes.Buffer
	stop := func() {}
	start := time.Now()
	if collected && person && !debug && !accessible() {
		c.Stderr = &held
		c.WaitDelay = 2 * time.Second // a process the agent left running keeps the pipe open
		stop = spin(cmd.ErrOrStderr())
	} else {
		fmt.Fprintln(cmd.ErrOrStderr(), "Running the agent. This can take a few minutes.")
	}
	err = c.Run()
	stop()
	if errors.Is(err, exec.ErrWaitDelay) { // only returned when the agent itself succeeded
		err = nil
	}
	if held.Len() > 0 && (err != nil || printable(answer.String()) == "") {
		cmd.ErrOrStderr().Write(held.Bytes())
	}
	slog.Debug("exec", "argv", c.Args, "dir", c.Dir, "exit", c.ProcessState.ExitCode(), "took", time.Since(start), "err", err)
	if err != nil {
		return fmt.Errorf("the agent command failed: %w", err)
	}
	return nil
}

// spin redraws one line with a spinner and the time taken until stop is called, which
// erases it. It leaves the terminal's mode alone, so Ctrl+C works as usual.
func spin(w io.Writer) (stop func()) {
	frames := spinner.MiniDot
	start := time.Now()
	quit, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		tick := time.NewTicker(frames.FPS)
		defer tick.Stop()
		for i := 0; ; i++ {
			fmt.Fprintf(w, "\r%s Running the agent (%s)", frames.Frames[i%len(frames.Frames)], time.Since(start).Truncate(time.Second))
			select {
			case <-quit:
				fmt.Fprint(w, "\r\x1b[K")
				return
			case <-tick.C:
			}
		}
	}()
	return func() { close(quit); <-done }
}

// runSession has the agent work through the open session, then closes it. An agent that
// may run commands has often closed it already, because the document tells it to.
func runSession(cmd *cobra.Command, w *wiki.Wiki, command, doc string) error {
	session := w.Session()
	head, changes, err := w.Snapshot()
	if err != nil {
		return errors.Join(err, w.Unlock())
	}
	runErr := runAgent(cmd, w, command, doc, cmd.OutOrStdout())
	s := w.Session()
	open := s != nil && s.String() == session.String()
	if runErr != nil {
		if !open {
			return runErr
		}
		return errors.Join(runErr, errors.New("nothing committed: edits are left in place"+stillPending(session)), w.Unlock())
	}
	newHead, newChanges, err := w.Snapshot()
	if err != nil {
		return err
	}
	switch {
	case open && newChanges == changes:
		// Committing would record an ingest's batch as ingested, and lose it.
		return errors.New("the agent changed nothing, so nothing is committed. Check that its command lets it edit the wiki. The session is still open: run loremd commit if no page needs a change, or loremd commit --abort to try again")
	case open:
		return closeSession(cmd, w, s)
	case newHead == head:
		return errors.New("the agent abandoned the session: nothing committed" + stillPending(session))
	}
	fmt.Fprintf(cmd.OutOrStdout(), "The agent committed its changes to %s\n", w.Root)
	return nil
}

// deliveredEnv names the file where pull --deliver notes each source it finished, so
// the loremd that started the agent knows. The wiki can't tell it: pulling unchanged
// content again on the same day changes nothing there.
const deliveredEnv = "LOREMD_DELIVERED"

// noteDelivered records that a delivery finished source, if a loremd is waiting to know.
func noteDelivered(source string) error {
	path := os.Getenv(deliveredEnv)
	if path == "" {
		return nil
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(f, source)
	return errors.Join(err, f.Close())
}

// pullWithAgent has the agent finish the waiting sources, if a person at a terminal has
// one to use, and returns those still waiting. The caller must have released the lock,
// because the agent's loremd pull --deliver takes it.
func pullWithAgent(cmd *cobra.Command, w *wiki.Wiki, waiting []pendingSource) ([]pendingSource, error) {
	if !interactive() {
		return waiting, nil
	}
	command, err := agentCommand(cmd, false)
	if err != nil || command == "" {
		return waiting, err
	}
	dir, err := agentDir()
	if err != nil {
		return waiting, err
	}
	// Under the agent's own folder, where it may write files.
	results, err := os.MkdirTemp(dir, "pull-")
	if err != nil {
		return waiting, err
	}
	defer os.RemoveAll(results)
	note := filepath.Join(results, "delivered")
	if err := os.WriteFile(note, nil, 0o600); err != nil {
		return waiting, err
	}
	if err := os.Setenv(deliveredEnv, note); err != nil { // runAgent passes the environment on
		return waiting, err
	}
	defer os.Unsetenv(deliveredEnv)

	var input strings.Builder
	fmt.Fprintf(&input, "# Sources to pull\n\nThe wiki is at %s\n\nThe results folder is %s\n\n", visible(w.Root), visible(results))
	if err := printCalls(&input, waiting); err != nil {
		return waiting, err
	}
	doc, err := agentDocument(w, input.String(), pullDoc)
	if err != nil {
		return waiting, err
	}
	runErr := runAgent(cmd, w, command, doc, cmd.OutOrStdout())
	b, err := os.ReadFile(note)
	if err != nil {
		return waiting, errors.Join(runErr, err)
	}
	delivered := strings.Split(string(b), "\n")
	var done, tools []string
	var left []pendingSource
	for _, p := range waiting {
		if slices.Contains(delivered, p.Source) {
			done = append(done, p.Source)
			continue
		}
		left = append(left, p)
		for _, c := range p.Calls {
			if !slices.Contains(tools, c.Tool) {
				tools = append(tools, c.Tool)
			}
		}
	}
	if len(done) > 0 {
		fmt.Fprintf(cmd.OutOrStdout(), "The agent pulled %s\n", strings.Join(done, ", "))
	}
	if runErr != nil || len(left) == 0 {
		return left, runErr
	}
	path, err := wiki.UserConfigPath()
	if err != nil {
		return left, err
	}
	return left, fmt.Errorf("the agent left %d source(s) unfinished. Check that it may use %s: allow tools in the agent command in %s, or in the agent's own settings",
		len(left), visible(strings.Join(tools, ", ")), path)
}
