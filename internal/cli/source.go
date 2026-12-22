package cli

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"charm.land/huh/v2"
	"github.com/linaking/loremd/internal/connector"
	"github.com/linaking/loremd/internal/wiki"
	"github.com/spf13/cobra"
)

func addCmd() *cobra.Command {
	var name, every string
	var once, proposed, yes, force bool
	cmd := &cobra.Command{
		Use:   "add [source-kind] [target]",
		Short: "Preview a source, confirm, write its summary page and pull it",
		Args:  cobra.MaximumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) (err error) {
			w, err := resolve(cmd)
			if err != nil {
				return err
			}
			sourceKind, err := arg(args, 0, "the source kind", func() (string, error) { return askSelect("Source kind", connector.SourceKinds()) })
			if err != nil {
				return err
			}
			c, err := connector.Get(sourceKind)
			if err != nil {
				return err
			}
			d, err := c.Describe()
			if err != nil {
				return err
			}
			target, err := arg(args, 1, "the target", func() (string, error) { return askString("Target: "+d.Summary, "") })
			if err != nil {
				return err
			}
			interval, err := intervalFlag(every, once)
			if err != nil {
				return err
			}
			if !cmd.Flags().Changed("proposed") && interactive() {
				if proposed, err = askConfirm("Does it describe a proposed change, rather than what exists?"); err != nil {
					return err
				}
			}

			if err := lock(cmd, w, "add", force); err != nil {
				return err
			}
			defer func() { err = errors.Join(err, w.Unlock()) }()

			p, err := c.Preview(connector.Request{Protocol: connector.Protocol, Message: "preview", Target: target})
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			fmt.Fprintf(out, "%s would pull %d file(s):\n", p.Title, len(p.Files))
			for _, f := range p.Files {
				fmt.Fprintf(out, "  %s\n", f)
			}
			if !cmd.Flags().Changed("name") {
				if name, err = sourceName(w, p.Title); err != nil {
					return err
				}
			}
			if !yes {
				if !interactive() {
					return fmt.Errorf("not added: rerun with --yes to add it as %q", name)
				}
				ok, err := askConfirm(fmt.Sprintf("Add it as %q?", name))
				if err != nil || !ok {
					fmt.Fprintln(out, "Not added.")
					return err
				}
			}

			src := &wiki.Source{SourceKind: sourceKind, Target: target, Interval: interval, Proposed: proposed}
			if err := w.AddSource(name, src); err != nil {
				return err
			}
			approved, err := approve(out, w, src, c)
			if err != nil {
				return errors.Join(err, w.RemoveSource(src))
			}
			if !approved {
				if _, _, err := w.Commit("add", name, src); err != nil {
					return err
				}
				fmt.Fprintf(out, "Added %s without pulling it: %s\n", name, unapprovedHint)
				return nil
			}
			if err := w.Pull(src, c, time.Now()); err != nil {
				return errors.Join(err, w.RemoveSource(src))
			}
			if _, _, err := w.Commit("add", name, src); err != nil {
				return err
			}
			fmt.Fprintf(out, "Added %s and pulled it into %s\n", name, src.Raw)
			return nil
		},
	}
	cmd.Flags().StringVar(&name, "name", "", "summary page name (default: the source's title)")
	cmd.Flags().StringVar(&every, "every", "", "follow the source, pulling again every interval in days or weeks, like 7d or 4w")
	cmd.Flags().BoolVar(&once, "once", false, "a one-off source, pulled now and refreshed only on request")
	cmd.Flags().BoolVar(&proposed, "proposed", false, "the source describes a proposed change, not what exists")
	cmd.Flags().BoolVar(&yes, "yes", false, "add without asking to confirm the preview")
	cmd.Flags().BoolVar(&force, "force", false, "remove another holder's lock first, printing whose it was")
	return cmd
}

// intervalFlag reads --every or --once, asking at a terminal when neither is given.
func intervalFlag(every string, once bool) (string, error) {
	var interval string
	var err error
	switch {
	case once && every != "":
		return "", errors.New("pass --every or --once, not both")
	case once:
		interval = "once"
	case every != "":
		interval = every
	case interactive():
		if interval, err = askString(`Pull again every (for example 4w or 7d), or "once"`, "once"); err != nil {
			return "", err
		}
	default:
		return "", missing("--every or --once")
	}
	_, err = wiki.ParseInterval(interval)
	return interval, err
}

// sourceName is the summary page's name: the source's title, or when that's
// taken, a name asked for at a terminal or "<title> (source)" without one
// (architecture decision 23).
func sourceName(w *wiki.Wiki, title string) (string, error) {
	free := func(name string) (bool, error) {
		if wiki.ValidName(name) != nil {
			return false, nil
		}
		taken, err := w.NameTaken(name)
		return !taken, err
	}
	if ok, err := free(title); ok || err != nil {
		return title, err
	}
	suggestion, prompt := "", "Name for the summary page"
	if title != "" {
		suggestion, prompt = title+" (source)", fmt.Sprintf("%q is taken. Name for the summary page", title)
	}
	if interactive() {
		// Ask until the name is free, so the user never confirms a name AddSource will refuse.
		for {
			name, err := askString(prompt, suggestion)
			if ok, ferr := free(name); err != nil || ferr != nil || ok {
				return name, errors.Join(err, ferr)
			}
			suggestion, prompt = name, fmt.Sprintf("%q is taken or isn't a valid page name. Try another", name)
		}
	}
	if title == "" {
		return "", errors.New("the source has no title; pass --name")
	}
	if ok, err := free(suggestion); ok || err != nil {
		return suggestion, err
	}
	return "", fmt.Errorf("no free name for the summary page (tried %q and %q); pass --name", title, suggestion)
}

const unapprovedHint = "not approved on this machine. A person can approve it by running `loremd pull <source>` in a terminal."

// approve reports whether s may run on this machine, asking the person at the
// terminal if nobody has approved its exact target yet. Without a terminal the
// answer is no, and no flag changes that: the agent can pass any flag (ADR 0008).
func approve(out io.Writer, w *wiki.Wiki, s *wiki.Source, c connector.Connector) (bool, error) {
	ok, err := w.Approved(s)
	if ok || err != nil || !interactive() {
		return ok, err
	}
	a, ok := c.(connector.Approvable)
	if !ok {
		return false, fmt.Errorf("a %s source can't be approved", s.SourceKind)
	}
	text, err := a.ApprovalText(s.Target)
	if err != nil {
		return false, err
	}
	fmt.Fprintf(out, "\n%s is a %s source:\n\n  %s\n\n", visible(s.Name), s.SourceKind, visible(text))
	if ok, err := askConfirm("Run this on this machine?"); err != nil || !ok {
		return false, err
	}
	return true, w.Approve(s, time.Now())
}

// visible quotes a string holding anything that doesn't print, such as an escape
// sequence, so a pushed target can't hide part of itself from the person approving it.
func visible(s string) string {
	if strings.ContainsFunc(s, func(r rune) bool { return !unicode.IsPrint(r) }) || !utf8.ValidString(s) {
		return strconv.Quote(s)
	}
	return s
}

func pullCmd() *cobra.Command {
	var force bool
	cmd := &cobra.Command{
		Use:   "pull [source]",
		Short: "Pull what's due from every source, or pull one source now",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) (err error) {
			w, err := resolve(cmd)
			if err != nil {
				return err
			}
			if err := lock(cmd, w, "pull", force); err != nil {
				return err
			}
			defer func() { err = errors.Join(err, w.Unlock()) }()

			srcs, err := w.Sources()
			if err != nil {
				return err
			}
			now := time.Now()
			out, errOut := cmd.OutOrStdout(), cmd.ErrOrStderr()
			var due, pulledSrcs []*wiki.Source
			var pulled, failed, unapproved []string
			fail := func(s *wiki.Source, err error) {
				fmt.Fprintf(errOut, "%s: %v\n", s.Name, err)
				failed = append(failed, s.Name)
			}
			if len(args) == 1 {
				s, err := findSource(srcs, args[0])
				if err != nil {
					return err
				}
				srcs = []*wiki.Source{s}
			}
			for _, s := range srcs {
				isDue, err := s.Due(now)
				if err != nil {
					fail(s, err)
					continue
				}
				if !isDue && len(args) == 0 {
					continue
				}
				due = append(due, s)
			}
			if len(due) == 0 && len(failed) == 0 {
				fmt.Fprintln(out, "Nothing is due.")
				return nil
			}
			// Ask for every approval before pulling anything, so quitting at a
			// prompt leaves no pulled source uncommitted.
			var ready []*wiki.Source
			for _, s := range due {
				c, err := connector.Get(s.SourceKind)
				if err != nil {
					fail(s, err)
					continue
				}
				ok, err := approve(out, w, s, c)
				switch {
				case errors.Is(err, huh.ErrUserAborted):
					return err
				case err != nil:
					fail(s, err)
				case ok:
					ready = append(ready, s)
				default:
					unapproved = append(unapproved, s.Name)
				}
			}
			for _, s := range ready {
				c, err := connector.Get(s.SourceKind)
				if err == nil {
					err = w.Pull(s, c, now)
				}
				if err != nil {
					fail(s, err)
					continue
				}
				pulled = append(pulled, s.Name)
				pulledSrcs = append(pulledSrcs, s)
			}
			if len(unapproved) > 0 {
				fmt.Fprintf(errOut, "Skipped %s: %s\n", strings.Join(unapproved, ", "), unapprovedHint)
			}
			if len(pulled) > 0 {
				_, committed, err := w.Commit("pull", strings.Join(pulled, ", "), pulledSrcs...)
				if err != nil {
					return err
				}
				if committed {
					fmt.Fprintf(out, "Pulled %s\n", strings.Join(pulled, ", "))
				} else {
					fmt.Fprintf(out, "Nothing new from %s\n", strings.Join(pulled, ", "))
				}
			}
			if len(failed) > 0 {
				return fmt.Errorf("%d source(s) failed and will be retried next time: %s", len(failed), strings.Join(failed, ", "))
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&force, "force", false, "remove another holder's lock first, printing whose it was")
	return cmd
}

// findSource finds a source by name, ignoring case.
func findSource(srcs []*wiki.Source, name string) (*wiki.Source, error) {
	i := slices.IndexFunc(srcs, func(s *wiki.Source) bool { return strings.EqualFold(s.Name, name) })
	if i < 0 {
		return nil, fmt.Errorf("no source named %q", name)
	}
	return srcs[i], nil
}
