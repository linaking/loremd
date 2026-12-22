package cli

import (
	"fmt"
	"text/tabwriter"

	"github.com/linaking/loremd/internal/connector"
	"github.com/spf13/cobra"
)

func connectorsCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "connectors",
		Short: "List the source kinds this machine can use, and any connector that can't be used and why",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			tw := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 0, 2, ' ', 0)
			fmt.Fprintln(tw, "KIND\tORIGIN\tPROTOCOL\tSTATUS")
			for _, c := range connector.List() {
				protocol := "-"
				if c.Protocol != 0 {
					protocol = fmt.Sprint(c.Protocol)
				}
				fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", c.SourceKind, c.Origin, protocol, c.Status)
			}
			return tw.Flush()
		},
	}
}
