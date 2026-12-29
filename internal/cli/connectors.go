package cli

import (
	"fmt"
	"strings"
	"text/tabwriter"

	"github.com/linaking/loremd/v2/internal/connector"
	"github.com/spf13/cobra"
)

func connectorsCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "connectors",
		Short: "List the source kinds this machine can use, and any connector that can't be used and why",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			headers := []string{"KIND", "ORIGIN", "PROTOCOL", "STATUS"}
			var rows [][]string
			for _, c := range connector.List() {
				protocol := "-"
				if c.Protocol != 0 {
					protocol = fmt.Sprint(c.Protocol)
				}
				rows = append(rows, []string{visible(c.SourceKind), visible(c.Origin), protocol, visible(c.Status)})
			}
			out := cmd.OutOrStdout()
			if width, ok := styled(out); ok {
				printTable(out, width, headers, rows)
				return nil
			}
			tw := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
			for _, row := range append([][]string{headers}, rows...) {
				fmt.Fprintln(tw, strings.Join(row, "\t"))
			}
			return tw.Flush()
		},
	}
}
