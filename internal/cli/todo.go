package cli

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"charm.land/huh/v2"
	"github.com/linaking/loremd/internal/wiki"
	"github.com/spf13/cobra"
)

// markDone marks a todo done and commits it the way loremd commit does.
func markDone(cmd *cobra.Command, w *wiki.Wiki, page string, line int) (err error) {
	if err := w.Lock("todo"); err != nil {
		return err
	}
	defer func() { err = errors.Join(err, w.Unlock()) }()
	t, err := w.Done(page, line)
	if err != nil {
		return err
	}
	return commitLocked(cmd, w, "todo", "done: "+t.Text)
}

func todoCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "todo",
		Short: "List open todos across the wiki; at a terminal, pick one to mark done",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			w, err := resolve(cmd)
			if err != nil {
				return err
			}
			todos, err := w.Todos()
			if err != nil {
				return err
			}
			if len(todos) == 0 {
				fmt.Fprintln(cmd.OutOrStdout(), "No open todos.")
				return nil
			}
			labels := make([]string, len(todos))
			for i, t := range todos {
				labels[i] = t.String()
			}
			if !interactive() {
				fmt.Fprintln(cmd.OutOrStdout(), strings.Join(labels, "\n"))
				return nil
			}
			picked, err := askSelect("Mark a todo done (Ctrl+C to leave them all open)", labels)
			if errors.Is(err, huh.ErrUserAborted) {
				return nil
			}
			if err != nil {
				return err
			}
			t := todos[slices.Index(labels, picked)]
			return markDone(cmd, w, t.Path, t.Line)
		},
	}
	cmd.AddCommand(&cobra.Command{
		Use:   "done <page>:<line>",
		Short: "Mark a todo done and commit, like loremd commit",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			i := strings.LastIndex(args[0], ":")
			line, err := strconv.Atoi(args[0][i+1:])
			if i < 0 || err != nil || line < 1 {
				return fmt.Errorf("want <page>:<line>, like entity/Ledger.md:12, got %q", args[0])
			}
			w, err := resolve(cmd)
			if err != nil {
				return err
			}
			return markDone(cmd, w, args[0][:i], line)
		},
	})
	return cmd
}
