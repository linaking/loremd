package cli

import (
	_ "embed"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/linaking/loremd/internal/wiki"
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
)

const agentHelp = `

With an agent command in your user config (~/.config/loremd/config.toml), loremd runs
the agent itself. The command is any shell command that reads its instructions on stdin.
It starts outside the wiki, with the wiki's path in $LOREMD_WIKI. For Claude Code:

  [agent]
  command = 'claude -p --permission-mode acceptEdits --allowedTools "Bash(loremd *)" --add-dir "$LOREMD_WIKI"'

Without one, or with --print, it prints the same instructions for the calling agent.`

// agentDocument is the one document an operation gives the agent, in both modes:
// the rules, the schema, the input and the operation's instructions.
func agentDocument(w *wiki.Wiki, input, instructions string) (string, error) {
	schema, err := w.Schema()
	if err != nil {
		return "", err
	}
	root := "'" + strings.ReplaceAll(w.Root, "'", `'\''`) + "'" // quoted for the shell
	fill := func(doc string) string { return strings.ReplaceAll(doc, "{{wiki}}", root) }
	return fmt.Sprintf("%s\n%s\n%s\n%s", fill(rulesDoc), schema, input, fill(instructions)), nil
}

// agentCommand is the configured agent command, or "" for print mode.
func agentCommand(print bool) (string, error) {
	if print {
		return "", nil
	}
	uc, err := wiki.LoadUserConfig()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(uc.Agent.Command), nil
}

// runAgent pipes doc to the agent command and its answer to out.
//
// It never runs in the wiki: an agent may load settings and hooks from the directory
// it starts in, and a teammate can push those (the reasoning of ADR 0008).
func runAgent(cmd *cobra.Command, w *wiki.Wiki, command, doc string, out io.Writer) error {
	cache, err := os.UserCacheDir()
	if err != nil {
		return err
	}
	dir := filepath.Join(cache, "loremd", "agent")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	fmt.Fprintln(cmd.ErrOrStderr(), "Running the agent. This can take a few minutes.")
	c := exec.Command("sh", "-c", command)
	c.Dir, c.Env = dir, append(os.Environ(), "LOREMD_WIKI="+w.Root)
	c.Stdin, c.Stdout, c.Stderr = strings.NewReader(doc), out, cmd.ErrOrStderr()
	start := time.Now()
	err = c.Run()
	slog.Debug("exec", "argv", c.Args, "dir", c.Dir, "exit", c.ProcessState.ExitCode(), "took", time.Since(start), "err", err)
	if err != nil {
		return fmt.Errorf("the agent command failed: %w", err)
	}
	return nil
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
