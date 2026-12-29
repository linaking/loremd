package cli

import (
	"errors"
	"fmt"
	"slices"

	"github.com/linaking/loremd/v2/internal/tui"

	"github.com/spf13/cobra"
)

func renameCmd() *cobra.Command {
	var force bool
	cmd := &cobra.Command{
		Use:   "rename [page] [new title]",
		Short: "Rename a page or source, update every reference to it and commit once",
		Args:  cobra.MaximumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) (err error) {
			w, err := resolve(cmd)
			if err != nil {
				return err
			}
			if len(args) < 2 && !force && appCanOpen() {
				start := tui.Start{Screen: tui.StartRename}
				if len(args) == 1 {
					start.Name = args[0]
				}
				return openApp(cmd, w, start)
			}
			if err := lock(cmd, w, "rename", force); err != nil {
				return err
			}
			defer func() { err = errors.Join(err, w.Unlock()) }()
			// Checked before asking anything, so nobody answers prompts for nothing.
			if err := w.CheckClean(); err != nil {
				return err
			}

			page, err := arg(args, 0, "the page", func() (string, error) {
				names, err := w.PageNames()
				if err != nil {
					return "", err
				}
				if len(names) == 0 {
					return "", errors.New("no pages yet")
				}
				// A select shows its options as they are, so offer the quoted names.
				shown := make([]string, len(names))
				for i, n := range names {
					shown[i] = visible(n)
				}
				chosen, err := askSelect("Which page?", shown)
				if err != nil {
					return "", err
				}
				return names[slices.Index(shown, chosen)], nil
			})
			if err != nil {
				return err
			}
			title, err := arg(args, 1, "the new title", func() (string, error) { return askString("New title", "") })
			if err != nil {
				return err
			}
			old, name, err := w.Rename(page, title)
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Renamed %s to %s\n", visible(old), visible(name))
			return nil
		},
	}
	cmd.Flags().BoolVar(&force, "force", false, "remove another holder's lock first, printing whose it was")
	return cmd
}
