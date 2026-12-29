package cli

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/linaking/loremd/v2/internal/wiki"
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
			headers := []string{"NAME", "KIND", "TARGET", "INTERVAL", "STATE", "PULLED"}
			var rows [][]string
			for _, s := range srcs {
				state, pulled := "shipped", s.Pulled
				if s.Proposed {
					state = "proposed"
				}
				if pulled == "" {
					pulled = "never"
				}
				kind, target, interval := s.SourceKind, s.Target, s.Interval
				if s.Adopted() {
					kind, target, interval, pulled = "-", "-", "-", "-"
				}
				rows = append(rows, []string{visible(s.Name), visible(kind), visible(target), visible(interval), state, visible(pulled)})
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
	name, err := arg(args, 0, "the source", func() (string, error) {
		if len(names) == 0 {
			return "", errors.New("no sources yet")
		}
		// A select shows its options as they are, so offer the quoted names.
		shown := make([]string, len(names))
		for i, n := range names {
			shown[i] = visible(n)
		}
		chosen, err := askSelect("Which source?", shown)
		if err != nil {
			return "", err
		}
		return names[slices.Index(shown, chosen)], nil
	})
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
			unchanged := every == "" && target == "" && mark == nil
			if unchanged && !interactive() {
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
			if unchanged {
				if mark, err = askEdit(s, &every, &target); err != nil {
					return err
				}
			}
			if s.Adopted() && (every != "" || target != "") {
				return fmt.Errorf("%s has no connector, so only --proposed and --shipped apply", s.Name)
			}
			if err := s.Edit(every, target, mark); err != nil {
				return err
			}
			if _, _, err := w.Commit("edit", s.Name); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Edited %s\n", visible(s.Name))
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

// askEdit asks what to change about s and its new value. It fills in every or target,
// or returns the new proposed mark.
func askEdit(s *wiki.Source, every, target *string) (*bool, error) {
	const interval, newTarget = "How often it's pulled", "Its target"
	mark := "Mark it proposed"
	if s.Proposed {
		mark = "Mark it shipped, so every file is ingested again"
	}
	if s.Adopted() {
		ok, err := askConfirm(mark + "?")
		if err != nil || !ok {
			return nil, err
		}
		proposed := !s.Proposed
		return &proposed, nil
	}
	var change string
	unless := func(c string) func() bool { return func() bool { return change != c } }
	e, t := s.Interval, s.Target
	if err := ask(
		question{field: picker("What do you want to change?", []string{interval, newTarget, mark}, &change)},
		question{intervalInput(&e), unless(interval)},
		question{input("Target", &t), unless(newTarget)},
	); err != nil {
		return nil, err
	}
	switch change {
	case interval:
		*every = e
	case newTarget:
		if t = strings.TrimSpace(t); t == "" {
			return nil, errors.New("the target is empty")
		}
		*target = t
	default:
		proposed := !s.Proposed
		return &proposed, nil
	}
	return nil, nil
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
			remove := force || len(links) == 0
			if !remove && person() {
				if remove, err = askConfirm("Remove it anyway, leaving broken links?"); err != nil {
					return err
				}
			}
			if !remove {
				return fmt.Errorf("not removed: %d link(s) to %s; fix them or pass --force", len(links), s.Name)
			}
			if err := w.RemoveSource(s); err != nil {
				return err
			}
			if _, _, err := w.Commit("remove", s.Name); err != nil {
				return err
			}
			fmt.Fprintf(out, "Removed %s and %s\n", visible(s.Name), visible(s.Raw))
			if len(links) > 0 {
				fmt.Fprintln(out, "Those links are now broken; loremd lint reports them.")
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&force, "force", false, "remove it even though pages link to it, leaving broken links")
	return cmd
}
