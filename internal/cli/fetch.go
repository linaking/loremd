package cli

import (
	"fmt"
	"github.com/linaking/loremd/v2/internal/ops"

	"github.com/linaking/loremd/v2/internal/connector"
	"github.com/spf13/cobra"
)

func fetchCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "fetch [url]",
		Short: "Print one web page as markdown, changing nothing",
		Long: `Print one web page as markdown, changing nothing in the wiki.

It only requests a host that one of this wiki's url sources is on, once a person has
approved that host on this machine.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			w, err := resolve(cmd)
			if err != nil {
				return err
			}
			target, err := arg(args, 0, "the URL", func() (string, error) { return askString("URL", "") })
			if err != nil {
				return err
			}
			if err := ops.MayFetch(w, target); err != nil {
				return err
			}
			page, err := connector.Fetch(target)
			if err != nil {
				return err
			}
			_, err = fmt.Fprintln(cmd.OutOrStdout(), printable(string(page)))
			return err
		},
	}
}
