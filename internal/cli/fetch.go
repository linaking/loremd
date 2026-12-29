package cli

import (
	"errors"
	"fmt"
	"slices"

	"github.com/linaking/loremd/v2/internal/connector"
	"github.com/linaking/loremd/v2/internal/wiki"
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
			if err := mayFetch(w, target); err != nil {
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

// mayFetch checks that target is on the host of one of w's url sources, and that a
// person approved that host here. A source alone isn't enough, as a teammate can
// push one, nor is an approval left over from a removed source.
func mayFetch(w *wiki.Wiki, target string) error {
	host, err := connector.ApprovalScope("url", target)
	if err != nil {
		return err
	}
	srcs, err := w.Sources()
	if err != nil {
		return err
	}
	registered := slices.ContainsFunc(srcs, func(s *wiki.Source) bool {
		on, err := connector.ApprovalScope("url", s.Target)
		return s.SourceKind == "url" && err == nil && on == host
	})
	if !registered {
		return fmt.Errorf("no url source of this wiki is on %s", visible(host))
	}
	approved, err := w.Approved(&wiki.Source{SourceKind: "url", Target: target})
	if err == nil && !approved {
		err = errors.New(visible(host) + " isn't approved on this machine. A person can approve it by running `loremd pull <source>` in a terminal.")
	}
	return err
}
