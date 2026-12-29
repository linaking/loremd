package cli

import (
	"errors"
	"fmt"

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

// commitLocked refuses raw sources changed without a pull, then lints the whole wiki and, if it passes, drops
// uncited.txt entries whose claim is cited or gone and commits once with op and title. The caller holds the lock. A failed lint leaves edits in place.
func commitLocked(cmd *cobra.Command, w *wiki.Wiki, op, title string) error {
	if err := w.CheckRaw(); err != nil {
		return fmt.Errorf("nothing committed: %w", err)
	}
	known, err := lintWiki(cmd.OutOrStdout(), w)
	if err != nil {
		return fmt.Errorf("%w; nothing committed, edits left in place", err)
	}
	if err := w.PruneUncited(known); err != nil {
		return err
	}
	changes, committed, err := w.Commit(op, title)
	if err != nil {
		return err
	}
	if !committed {
		fmt.Fprintln(cmd.OutOrStdout(), "Nothing to commit.")
		return nil
	}
	fmt.Fprintf(cmd.OutOrStdout(), "Committed %d page change(s) to %s\n", len(changes), w.Root)
	out := cmd.OutOrStdout()
	_, person := styled(out)
	for _, c := range changes {
		if !person {
			fmt.Fprintf(out, "  %s %s\n", c.Action, c.Name)
			continue
		}
		mark, style := "~", warnStyle
		switch c.Action {
		case "created":
			mark, style = "+", goodStyle
		case "deleted":
			mark, style = "-", badStyle
		}
		printStyled(out, "  "+style.Render(mark+" "+c.Action)+" "+visible(c.Name))
	}
	return nil
}

// closeSession commits a session's edits, recording exactly an ingest's batch as
// ingested, and releases the lock. If anything fails the session stays open.
func closeSession(cmd *cobra.Command, w *wiki.Wiki, s *wiki.Lock) error {
	// Mark before linting, so lint checks citations into the files just ingested.
	undo, err := w.MarkIngested(s.Batch)
	if err == nil {
		err = commitLocked(cmd, w, s.Operation, s.Title)
	}
	if err != nil {
		return errors.Join(err, undo(), errors.New("the session is still open: fix this and run loremd commit again"))
	}
	return w.Unlock()
}

// abortSession releases an open session's lock and leaves its edits in place.
func abortSession(cmd *cobra.Command, w *wiki.Wiki) error {
	s := w.Session()
	if s == nil {
		return errors.New("no session is open")
	}
	if err := w.Unlock(); err != nil {
		return err
	}
	fmt.Fprintf(cmd.OutOrStdout(), "Abandoned the session held by %s. Edits are left in place%s.\n", s, stillPending(s))
	return nil
}

// stillPending ends a message about a session that didn't commit.
func stillPending(s *wiki.Lock) string {
	if len(s.Batch) == 0 {
		return ""
	}
	return ", and its batch is still pending"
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
				return closeSession(cmd, w, s)
			}
			if err := lock(cmd, w, "commit", force); err != nil {
				return err
			}
			defer func() { err = errors.Join(err, w.Unlock()) }()

			return commitLocked(cmd, w, "edit", "hand edits")
		},
	}
	cmd.Flags().BoolVar(&force, "force", false, "remove another holder's lock first, printing whose it was")
	cmd.Flags().BoolVar(&abort, "abort", false, "abandon the open session: release its lock and leave edits in place")
	cmd.MarkFlagsMutuallyExclusive("force", "abort")
	return cmd
}
