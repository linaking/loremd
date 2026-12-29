package cli

import (
	"bytes"
	_ "embed"
	"errors"
	"fmt"
	"github.com/linaking/loremd/v2/internal/ops"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"strings"
	"time"

	"charm.land/bubbles/v2/spinner"
	"github.com/linaking/loremd/v2/internal/wiki"
	"github.com/spf13/cobra"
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

// What ops shows a person or an agent is quoted the same way here.
var (
	visible    = ops.Visible
	oneLine    = ops.OneLine
	printable  = ops.Printable
	shellQuote = ops.ShellQuote
)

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

// runAgent pipes doc to the agent command and its answer to out. A caller that collects
// the answer in a strings.Builder has nothing on screen until the agent is done, so a
// person gets a spinner while they wait, and the agent's stderr only if it fails.
func runAgent(cmd *cobra.Command, w *wiki.Wiki, command, doc string, out io.Writer) error {
	c, err := ops.Agent(w, command, doc)
	if err != nil {
		return err
	}
	c.Stdout, c.Stderr = out, cmd.ErrOrStderr()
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

// runSession has the agent work through the open session, then closes it.
func runSession(cmd *cobra.Command, w *wiki.Wiki, command, doc string) error {
	c, byAgent, err := ops.RunSession(w, func() error { return runAgent(cmd, w, command, doc, cmd.OutOrStdout()) })
	if byAgent {
		fmt.Fprintf(cmd.OutOrStdout(), "The agent committed its changes to %s\n", w.Root)
		return nil
	}
	return reportCommit(cmd, w, c, err)
}

// pullWithAgent has the agent finish the waiting sources, if a person at a terminal has
// one to use, and returns those still waiting. The caller must have released the lock.
func pullWithAgent(cmd *cobra.Command, w *wiki.Wiki, waiting []ops.PendingSource) ([]ops.PendingSource, error) {
	if !interactive() {
		return waiting, nil
	}
	command, err := agentCommand(cmd, false)
	if err != nil || command == "" {
		return waiting, err
	}
	done, left, err := ops.PullWithAgent(w, waiting, func(doc string) error {
		return runAgent(cmd, w, command, doc, cmd.OutOrStdout())
	})
	if len(done) > 0 {
		fmt.Fprintf(cmd.OutOrStdout(), "The agent pulled %s\n", strings.Join(done, ", "))
	}
	return left, err
}
