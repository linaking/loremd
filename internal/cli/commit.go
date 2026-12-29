package cli

import (
	"errors"
	"fmt"
	"github.com/linaking/loremd/v2/internal/ops"

	"github.com/linaking/loremd/v2/internal/wiki"
	"github.com/spf13/cobra"
)

// lock takes the wiki's lock for op. With force, it first removes another
// holder's lock and says whose it was. Without it, a person is asked whether to.
func lock(cmd *cobra.Command, w *wiki.Wiki, op string, force bool) error {
	if force {
		held, err := w.BreakLock()
		if err != nil {
			return err
		}
		if held != nil {
			noteRemovedLock(cmd, held)
		}
	}
	err := w.Lock(op)
	var locked *wiki.LockedError
	if !errors.As(err, &locked) || !person() {
		return err
	}
	held, title := locked.Lock, "Remove the lock?"
	if held.Title != "" {
		fmt.Fprintf(cmd.OutOrStdout(), "A session is open, held by %s\n", held)
		title = "Remove its lock and abandon that session?"
	} else {
		fmt.Fprintf(cmd.OutOrStdout(), "The wiki is locked by %s\n", held)
	}
	ok, askErr := askConfirm(title)
	if askErr != nil || !ok {
		return errors.Join(askErr, err)
	}
	removed, err := w.BreakLockHeldBy(held)
	if err != nil {
		return err
	}
	if removed {
		noteRemovedLock(cmd, held)
	}
	return w.Lock(op) // fails, naming them, if someone else took the lock meanwhile
}

func noteRemovedLock(cmd *cobra.Command, held *wiki.Lock) {
	fmt.Fprintf(cmd.OutOrStdout(), "Removed the lock held by %s\n", held)
}

// reportCommit prints what a commit did, or what lint found, and returns err.
func reportCommit(cmd *cobra.Command, w *wiki.Wiki, c ops.Committed, err error) error {
	out := cmd.OutOrStdout()
	printByPage(out, c.Problems, badStyle)
	if !c.Done {
		if err == nil {
			fmt.Fprintln(out, "Nothing to commit.")
		}
		return err
	}
	fmt.Fprintf(out, "Committed %d page change(s) to %s\n", len(c.Changes), w.Root)
	_, person := styled(out)
	for _, ch := range c.Changes {
		if !person {
			fmt.Fprintf(out, "  %s %s\n", ch.Action, ch.Name)
			continue
		}
		mark, style := "~", warnStyle
		switch ch.Action {
		case "created":
			mark, style = "+", goodStyle
		case "deleted":
			mark, style = "-", badStyle
		}
		printStyled(out, "  "+style.Render(mark+" "+ch.Action)+" "+visible(ch.Name))
	}
	return err
}

// abortSession releases an open session's lock and leaves its edits in place.
func abortSession(cmd *cobra.Command, w *wiki.Wiki) error {
	s, err := ops.Abort(w)
	if err != nil {
		return err
	}
	fmt.Fprintf(cmd.OutOrStdout(), "Abandoned the session held by %s. Edits are left in place%s.\n", s, ops.StillPending(s))
	return nil
}

func commitCmd() *cobra.Command {
	var force, abort bool
	cmd := &cobra.Command{
		Use:   "commit",
		Short: "Close a session, or commit hand edits: lint, rebuild index.md, append to log.md, commit once",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) (err error) {
			w, err := resolve(cmd)
			if err != nil {
				return err
			}
			if abort {
				return abortSession(cmd, w)
			}
			if s := w.Session(); s != nil && !force {
				c, err := ops.CloseSession(w, s)
				return reportCommit(cmd, w, c, err)
			}
			if err := lock(cmd, w, "commit", force); err != nil {
				return err
			}
			defer func() { err = errors.Join(err, w.Unlock()) }()

			c, err := ops.Commit(w, "edit", "hand edits")
			return reportCommit(cmd, w, c, err)
		},
	}
	cmd.Flags().BoolVar(&force, "force", false, "remove another holder's lock first, printing whose it was")
	cmd.Flags().BoolVar(&abort, "abort", false, "abandon the open session: release its lock and leave edits in place")
	cmd.MarkFlagsMutuallyExclusive("force", "abort")
	return cmd
}
