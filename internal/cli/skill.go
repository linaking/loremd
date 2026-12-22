package cli

import (
	_ "embed"
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"
)

// The skill only routes to commands. What an operation needs is printed by its --print (ADR 0009).
//
//go:embed skill/SKILL.md
var skillDoc []byte

func skillCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "skill", Short: "Manage the agent skill"}
	cmd.AddCommand(&cobra.Command{
		Use:   "install",
		Short: "Install the skill for Claude Code, replacing an older copy",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			home, err := os.UserHomeDir()
			if err != nil {
				return err
			}
			// One of the two places specific to Claude Code, with the plugin marketplace (architecture decision 25).
			path := filepath.Join(home, ".claude", "skills", "loremd", "SKILL.md")
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				return err
			}
			if err := os.WriteFile(path, skillDoc, 0o644); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Installed the loremd skill at %s\n", path)
			return nil
		},
	})
	return cmd
}
