package cli

import (
	"errors"
	"fmt"

	"github.com/linaking/loremd/internal/wiki"
	"github.com/spf13/cobra"
)

// lock takes the wiki's lock for op. With force, it first removes another
// holder's lock and says whose it was.
func lock(cmd *cobra.Command, w *wiki.Wiki, op string, force bool) error {
	if force {
		held, err := w.BreakLock()
		if err != nil {
			return err
		}
		if held != nil {
			fmt.Fprintf(cmd.OutOrStdout(), "Removed the lock held by %s\n", held)
		}
	}
	return w.Lock(op)
}

// commitLocked lints the whole wiki and, if it passes, commits once with op
// and title. The caller holds the lock. A failed lint leaves edits in place.
func commitLocked(cmd *cobra.Command, w *wiki.Wiki, op, title string) error {
	if err := lintWiki(cmd.OutOrStdout(), w); err != nil {
		return fmt.Errorf("%w; nothing committed, edits left in place", err)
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
	for _, c := range changes {
		fmt.Fprintf(cmd.OutOrStdout(), "  %s %s\n", c.Action, c.Name)
	}
	return nil
}

func commitCmd() *cobra.Command {
	var force bool
	cmd := &cobra.Command{
		Use:   "commit",
		Short: "Commit hand edits: lint, rebuild index.md, append to log.md, commit once",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) (err error) {
			w, err := resolve(cmd)
			if err != nil {
				return err
			}
			if err := lock(cmd, w, "commit", force); err != nil {
				return err
			}
			defer func() { err = errors.Join(err, w.Unlock()) }()

			return commitLocked(cmd, w, "edit", "hand edits")
		},
	}
	cmd.Flags().BoolVar(&force, "force", false, "remove another holder's lock first, printing whose it was")
	return cmd
}
