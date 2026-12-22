package cli

import (
	"errors"
	"fmt"
	"text/tabwriter"

	"github.com/linaking/loremd/internal/wiki"
	"github.com/spf13/cobra"
)

func sourcesCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "sources",
		Short: "List sources with their kind, target, interval, proposed or shipped, and last pull",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			w, err := resolve(cmd)
			if err != nil {
				return err
			}
			srcs, err := w.Sources()
			if err != nil {
				return err
			}
			if len(srcs) == 0 {
				fmt.Fprintln(cmd.OutOrStdout(), "No sources.")
				return nil
			}
			tw := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 0, 2, ' ', 0)
			fmt.Fprintln(tw, "NAME\tKIND\tTARGET\tINTERVAL\tSTATE\tPULLED")
			for _, s := range srcs {
				state, pulled := "shipped", s.Pulled
				if s.Proposed {
					state = "proposed"
				}
				if pulled == "" {
					pulled = "never"
				}
				fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n", s.Name, s.SourceKind, s.Target, s.Interval, state, pulled)
			}
			return tw.Flush()
		},
	}
	cmd.AddCommand(sourcesEditCmd(), sourcesRemoveCmd())
	return cmd
}

// pickSource finds the source named in args[0], or asks for one at a terminal.
func pickSource(w *wiki.Wiki, args []string) (*wiki.Source, error) {
	srcs, err := w.Sources()
	if err != nil {
		return nil, err
	}
	names := make([]string, len(srcs))
	for i, s := range srcs {
		names[i] = s.Name
	}
	name, err := arg(args, 0, "the source", func() (string, error) { return askSelect("Which source?", names) })
	if err != nil {
		return nil, err
	}
	return findSource(srcs, name)
}

func sourcesEditCmd() *cobra.Command {
	var every, target string
	var once, proposed, shipped, force bool
	cmd := &cobra.Command{
		Use:   "edit [source]",
		Short: "Change a source's interval, target, or proposed/shipped mark",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) (err error) {
			var mark *bool
			switch {
			case proposed && shipped:
				return errors.New("pass --proposed or --shipped, not both")
			case proposed || shipped:
				mark = &proposed
			}
			if once && every != "" {
				return errors.New("pass --every or --once, not both")
			}
			if once {
				every = "once"
			}
			if every == "" && target == "" && mark == nil {
				return missing("--every, --once, --target, --proposed or --shipped")
			}
			w, err := resolve(cmd)
			if err != nil {
				return err
			}
			if err := lock(cmd, w, "edit", force); err != nil {
				return err
			}
			defer func() { err = errors.Join(err, w.Unlock()) }()

			s, err := pickSource(w, args)
			if err != nil {
				return err
			}
			if err := s.Edit(every, target, mark); err != nil {
				return err
			}
			if _, _, err := w.Commit("edit", s.Name); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Edited %s\n", s.Name)
			if target != "" {
				fmt.Fprintf(cmd.OutOrStdout(), "Run loremd pull %q to pull the new target now.\n", s.Name)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&every, "every", "", "pull again every interval in days or weeks, like 7d or 4w")
	cmd.Flags().BoolVar(&once, "once", false, "make it a one-off source, refreshed only on request")
	cmd.Flags().StringVar(&target, "target", "", "a new target for the source's connector")
	cmd.Flags().BoolVar(&proposed, "proposed", false, "mark the source as describing a proposed change")
	cmd.Flags().BoolVar(&shipped, "shipped", false, "mark the source shipped: what it describes exists now, so every file is ingested again")
	cmd.Flags().BoolVar(&force, "force", false, "remove another holder's lock first, printing whose it was")
	return cmd
}

func sourcesRemoveCmd() *cobra.Command {
	var force bool
	cmd := &cobra.Command{
		Use:   "remove [source]",
		Short: "Remove a source's summary page and raw folder, unless a page still links to it",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) (err error) {
			w, err := resolve(cmd)
			if err != nil {
				return err
			}
			// --force here overrides the links check, so the lock is never broken.
			if err := w.Lock("remove"); err != nil {
				return err
			}
			defer func() { err = errors.Join(err, w.Unlock()) }()

			s, err := pickSource(w, args)
			if err != nil {
				return err
			}
			links, err := w.LinksTo(s.Name)
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			for _, l := range links {
				fmt.Fprintln(out, l)
			}
			if len(links) > 0 && !force {
				return fmt.Errorf("not removed: %d link(s) to %s; fix them or pass --force", len(links), s.Name)
			}
			if err := w.RemoveSource(s); err != nil {
				return err
			}
			if _, _, err := w.Commit("remove", s.Name); err != nil {
				return err
			}
			fmt.Fprintf(out, "Removed %s and %s\n", s.Name, s.Raw)
			if len(links) > 0 {
				fmt.Fprintln(out, "Those links are now broken; loremd lint reports them.")
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&force, "force", false, "remove it even though pages link to it, leaving broken links")
	return cmd
}
