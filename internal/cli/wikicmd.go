package cli

import (
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/linaking/loremd/v2/internal/wiki"
	"github.com/spf13/cobra"
)

// arg returns args[i], or asks for it at a terminal, or fails naming what's missing.
func arg(args []string, i int, what string, ask func() (string, error)) (string, error) {
	if i < len(args) {
		return args[i], nil
	}
	if !interactive() {
		return "", missing(what)
	}
	return ask()
}

func pickWiki(uc *wiki.UserConfig, title string) func() (string, error) {
	return func() (string, error) {
		if len(uc.Wikis) == 0 {
			return "", fmt.Errorf("no named wikis yet")
		}
		return askSelect(title, slices.Sorted(maps.Keys(uc.Wikis)))
	}
}

func wikiCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "wiki", Short: "Manage named wikis and the default wiki"}

	// Each subcommand edits the user config; with saves it when fn succeeds.
	with := func(fn func(cmd *cobra.Command, args []string, uc *wiki.UserConfig) error) func(*cobra.Command, []string) error {
		return func(cmd *cobra.Command, args []string) error {
			uc, err := wiki.LoadUserConfig()
			if err != nil {
				return err
			}
			if err := fn(cmd, args, uc); err != nil {
				return err
			}
			return uc.Save()
		}
	}

	cmd.AddCommand(&cobra.Command{
		Use:   "list",
		Short: "List named wikis; * marks the default",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			uc, err := wiki.LoadUserConfig()
			if err != nil {
				return err
			}
			if len(uc.Wikis) == 0 {
				fmt.Fprintln(cmd.OutOrStdout(), "No named wikis yet. Start one with `loremd init`.")
				return nil
			}
			var rows [][]string
			for _, name := range slices.Sorted(maps.Keys(uc.Wikis)) {
				mark := " "
				if name == uc.Default {
					mark = "*"
				}
				rows = append(rows, []string{mark + " " + visible(name), visible(uc.Wikis[name])})
			}
			out := cmd.OutOrStdout()
			if width, ok := styled(out); ok {
				printTable(out, width, []string{"  NAME", "PATH"}, rows)
				return nil
			}
			tw := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
			for _, row := range rows {
				fmt.Fprintln(tw, strings.Join(row, "\t"))
			}
			return tw.Flush()
		},
	}, &cobra.Command{
		Use:   "add [name] [path]",
		Short: "Name an existing wiki on this machine",
		Args:  cobra.MaximumNArgs(2),
		RunE: with(func(cmd *cobra.Command, args []string, uc *wiki.UserConfig) error {
			// Ask for the path first so the name can default to its directory name.
			path, err := arg(args, 1, "the wiki's path", func() (string, error) { return askString("Path to the wiki", ".") })
			if err != nil {
				return err
			}
			name, err := arg(args, 0, "the wiki's name", func() (string, error) {
				abs, _ := filepath.Abs(path)
				return askString("Name for this wiki", filepath.Base(abs))
			})
			if err != nil {
				return err
			}
			if err := uc.AddWiki(name, path); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Added wiki %s at %s\n", name, uc.Wikis[name])
			return nil
		}),
	}, &cobra.Command{
		Use:   "remove [name]",
		Short: "Forget a wiki's name on this machine; the wiki itself is untouched",
		Args:  cobra.MaximumNArgs(1),
		RunE: with(func(cmd *cobra.Command, args []string, uc *wiki.UserConfig) error {
			name, err := arg(args, 0, "the wiki's name", pickWiki(uc, "Remove which wiki?"))
			if err != nil {
				return err
			}
			if _, ok := uc.Wikis[name]; !ok {
				return fmt.Errorf("no wiki named %q", name)
			}
			delete(uc.Wikis, name)
			if uc.Default == name {
				uc.Default = ""
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Removed wiki %s (its files are untouched)\n", name)
			return nil
		}),
	}, &cobra.Command{
		Use:   "default [name]",
		Short: "Set the default wiki",
		Args:  cobra.MaximumNArgs(1),
		RunE: with(func(cmd *cobra.Command, args []string, uc *wiki.UserConfig) error {
			name, err := arg(args, 0, "the wiki's name", pickWiki(uc, "Default wiki"))
			if err != nil {
				return err
			}
			if _, ok := uc.Wikis[name]; !ok {
				return fmt.Errorf("no wiki named %q; name it first with `loremd wiki add`", name)
			}
			uc.Default = name
			fmt.Fprintf(cmd.OutOrStdout(), "Default wiki is now %s\n", name)
			return nil
		}),
	})
	return cmd
}
