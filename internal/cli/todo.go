package cli

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"charm.land/huh/v2"
	"github.com/linaking/loremd/v2/internal/wiki"
	"github.com/spf13/cobra"
)

// markDone marks todos done and commits them once, the way loremd commit does.
func markDone(cmd *cobra.Command, w *wiki.Wiki, at ...wiki.Todo) (err error) {
	if err := w.Lock("todo"); err != nil {
		return err
	}
	defer func() { err = errors.Join(err, w.Unlock()) }()
	done, err := w.Done(at...)
	if err != nil {
		return err
	}
	texts := make([]string, len(done))
	for i, t := range done {
		texts[i] = t.Text
	}
	return commitLocked(cmd, w, "todo", "done: "+strings.Join(texts, "; "))
}

func todoCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "todo",
		Short: "List open todos across the wiki; at a terminal, pick any to mark done",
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
			picked, err := askMultiSelect("Mark todos done (Ctrl+C to leave them all open)", labels)
			if errors.Is(err, huh.ErrUserAborted) {
				return nil
			}
			if err != nil {
				return err
			}
			if len(picked) == 0 {
				fmt.Fprintln(cmd.OutOrStdout(), "No todos picked, so none are marked done.")
				return nil
			}
			at := make([]wiki.Todo, len(picked))
			for i, p := range picked {
				at[i] = todos[p]
			}
			return markDone(cmd, w, at...)
		},
	}
	cmd.AddCommand(&cobra.Command{
		Use:   "done [<page>:<line>]",
		Short: "Mark a todo done and commit, like loremd commit",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 {
				if !interactive() {
					return missing("the todo, as <page>:<line>")
				}
				return cmd.Parent().RunE(cmd, args) // loremd todo's picker
			}
			i := strings.LastIndex(args[0], ":")
			line, err := strconv.Atoi(args[0][i+1:])
			if i < 0 || err != nil || line < 1 {
				return fmt.Errorf("want <page>:<line>, like pages/ent-Ledger.md:12, got %q", args[0])
			}
			w, err := resolve(cmd)
			if err != nil {
				return err
			}
			return markDone(cmd, w, wiki.Todo{Path: args[0][:i], Line: line})
		},
	})
	return cmd
}
