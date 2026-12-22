package cli

import (
	"fmt"
	"io"

	"github.com/linaking/loremd/internal/wiki"
	"github.com/spf13/cobra"
)

// lintWiki prints every problem lint finds in w and returns an error naming
// how many there were, so the command exits non-zero.
func lintWiki(out io.Writer, w *wiki.Wiki) error {
	problems, err := w.Lint()
	if err != nil {
		return err
	}
	for _, p := range problems {
		fmt.Fprintln(out, p)
	}
	if len(problems) > 0 {
		return fmt.Errorf("lint found %d problem(s)", len(problems))
	}
	return nil
}

func lintCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "lint",
		Short: "Check the wiki without an LLM: citations, links, parents, orphans and name clashes",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			w, err := resolve(cmd)
			if err != nil {
				return err
			}
			if err := lintWiki(cmd.OutOrStdout(), w); err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), "No problems found.")
			return nil
		},
	}
}
