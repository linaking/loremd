package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"charm.land/huh/v2"
	"github.com/linaking/loremd/internal/connector"
	"github.com/linaking/loremd/internal/wiki"
	"github.com/spf13/cobra"
)

func addCmd() *cobra.Command {
	var name, every, branch string
	var once, proposed, yes, force, print, track bool
	cmd := &cobra.Command{
		Use:   "add [source-kind] [target]",
		Short: "Preview a source, confirm, write its summary page and pull it",
		Args:  cobra.MaximumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) (err error) {
			if print && len(args) > 0 {
				return errors.New("--print only prints the instructions for adding a source; pass it alone, or drop it to add this source")
			}
			if cmd.Flags().Changed("branch") && !track {
				return errors.New("--branch needs --track")
			}
			w, err := resolve(cmd)
			if err != nil {
				return err
			}
			if print {
				doc, err := addSourceDocument(w)
				if err != nil {
					return err
				}
				_, err = io.WriteString(cmd.OutOrStdout(), doc)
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
			if !cmd.Flags().Changed("track") && sourceKind == "git" && connector.Untracked(target) && interactive() {
				answer, err := askString("Branch of its origin to track (empty: read the files on disk)", "")
				if err != nil {
					return err
				}
				if answer = strings.TrimSpace(answer); answer != "" {
					track, branch = true, answer
				}
			}
			if track {
				if sourceKind != "git" {
					return errors.New("--track is only for a git source")
				}
				if target, err = connector.Track(target, branch); err != nil {
					return err
				}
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
			unlock := sync.OnceValue(w.Unlock)
			defer func() { err = errors.Join(err, unlock()) }()

			p, err := c.Preview(connector.Request{Protocol: connector.Protocol, Message: "preview", Target: target})
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			if len(p.Calls) > 0 {
				fmt.Fprintf(out, "%s needs the agent, which would start with %d call(s):\n", p.Title, len(p.Calls))
				for _, c := range p.Calls {
					fmt.Fprintf(out, "  %s %s\n", c.Tool, c.Arguments)
				}
			} else {
				fmt.Fprintf(out, "%s would pull %d file(s):\n", p.Title, len(p.Files))
				for _, f := range p.Files {
					fmt.Fprintf(out, "  %s\n", f)
				}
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
			err = w.Pull(src, c, time.Now())
			var needs *wiki.NeedsAgentError
			if err != nil && !errors.As(err, &needs) {
				return errors.Join(err, w.RemoveSource(src))
			}
			if _, _, err := w.Commit("add", name, src); err != nil {
				return err
			}
			var agentErr error
			if needs != nil {
				if err := unlock(); err != nil {
					return err
				}
				var left []pendingSource
				left, agentErr = pullWithAgent(cmd, w, []pendingSource{{name, needs.Round}})
				if len(left) > 0 {
					fmt.Fprintf(out, "Added %s. It isn't pulled yet: 1 source needs the agent (loremd pull --pending)\n", name)
					return agentErr
				}
			}
			fmt.Fprintf(out, "Added %s and pulled it into %s\n", name, src.Raw)
			return agentErr
		},
	}
	cmd.Flags().StringVar(&name, "name", "", "summary page name (default: the source's title)")
	cmd.Flags().StringVar(&every, "every", "", "follow the source, pulling again every interval in days or weeks, like 7d or 4w")
	cmd.Flags().BoolVar(&once, "once", false, "a one-off source, pulled now and refreshed only on request")
	cmd.Flags().BoolVar(&proposed, "proposed", false, "the source describes a proposed change, not what exists")
	cmd.Flags().BoolVar(&track, "track", false, "for a git source that's a local checkout: follow a branch of its origin, not the files on disk")
	cmd.Flags().StringVar(&branch, "branch", "main", "the branch --track follows")
	cmd.Flags().BoolVar(&yes, "yes", false, "add without asking to confirm the preview")
	cmd.Flags().BoolVar(&force, "force", false, "remove another holder's lock first, printing whose it was")
	cmd.Flags().BoolVar(&print, "print", false, "print the instructions for an agent adding a source, and add nothing")
	return cmd
}

// addSourceDocument is the document that tells an agent how to add a source, with
// the source kinds this machine can use as its input.
func addSourceDocument(w *wiki.Wiki) (string, error) {
	var b strings.Builder
	fmt.Fprintf(&b, "# Source kinds\n\nThe wiki is at %s\n\nEach source kind this machine can use, and what its target is:\n\n", visible(w.Root))
	for _, kind := range connector.SourceKinds() {
		c, err := connector.Get(kind)
		if err != nil {
			continue // loremd connectors says why
		}
		d, err := c.Describe()
		if err != nil {
			return "", err
		}
		fmt.Fprintf(&b, "- %s: %s\n", visible(kind), visible(d.Summary))
	}
	return agentDocument(w, b.String(), addSourceDoc)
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
// taken or invalid, a name asked for at a terminal or, without one, the first
// free of the title as a valid name and that plus " (source)" (architecture decision 23).
func sourceName(w *wiki.Wiki, title string) (string, error) {
	problem, err := nameProblem(w, title)
	if problem == "" || err != nil {
		return title, err
	}
	var tried []string
	if base := wiki.AsName(title); base == title {
		tried = []string{base + " (source)"}
	} else if base != "" {
		tried = []string{base, base + " (source)"}
	}
	free := ""
	for _, name := range tried {
		p, err := nameProblem(w, name)
		if err != nil {
			return "", err
		}
		if p == "" {
			free = name
			break
		}
	}
	if interactive() {
		suggestion, prompt := free, "Name for the summary page"
		if suggestion == "" && len(tried) > 0 {
			suggestion = tried[len(tried)-1]
		}
		if title != "" {
			prompt = problem + ". Name for the summary page"
		}
		// Ask until the name is free, so the user never confirms a name AddSource will refuse.
		for {
			name, err := askString(prompt, suggestion)
			if err != nil {
				return "", err
			}
			if problem, err = nameProblem(w, name); problem == "" || err != nil {
				return name, err
			}
			suggestion, prompt = name, problem+". Try another"
		}
	}
	if title == "" {
		return "", errors.New("the source has no title; pass --name")
	}
	if free == "" {
		return "", fmt.Errorf("no free name for the summary page (tried %q); pass --name", append([]string{title}, tried...))
	}
	return free, nil
}

// nameProblem says why a new source can't use name, or "" if it can.
func nameProblem(w *wiki.Wiki, name string) (string, error) {
	if err := wiki.ValidName(name); err != nil {
		return err.Error(), nil
	}
	if taken, err := w.NameTaken(name); taken || err != nil {
		return fmt.Sprintf("%q is taken", name), err
	}
	return "", nil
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
	var force, pending, deliver bool
	cmd := &cobra.Command{
		Use:   "pull [source]",
		Short: "Pull what's due from every source, or pull one source now",
		Long: `Pull what's due from every source, or pull one source now.

Some sources can only be reached by the agent, through MCP. At a terminal, loremd runs
your agent command to finish those (loremd ingest --help describes it). The agent must
be allowed to use the source's MCP tools: allow them in the agent command, such as
--allowedTools "Bash(loremd *)" "mcp__docs__search", or in the agent's own settings.

Without a terminal, or when an agent is the caller, a pull writes nothing for those and
counts them. The calling agent finishes them in two steps:

  loremd pull --pending [source]   prints the calls to make, as JSON:
      [{"source": ..., "calls": [{"tool": ..., "arguments": {...}}], "state": ...}]
  loremd pull --deliver <source>   reads what the calls returned, as JSON on stdin:
      {"results": [{"tool": ..., "arguments": {...}, "result": ...}], "state": ...}

Hand "state" back as it was printed, if it was. --deliver either pulls the source or
prints another round of calls in the same form as --pending.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) (err error) {
			if deliver && len(args) == 0 {
				return errors.New("--deliver needs the source's name")
			}
			w, err := resolve(cmd)
			if err != nil {
				return err
			}
			if pending {
				return printPending(cmd, w, args)
			}
			var delivery connector.Delivery
			if deliver {
				// Read before locking, so a slow agent doesn't hold the lock.
				if delivery, err = readDelivery(cmd.InOrStdin()); err != nil {
					return err
				}
			}
			if err := lock(cmd, w, "pull", force); err != nil {
				return err
			}
			unlock := sync.OnceValue(w.Unlock)
			defer func() { err = errors.Join(err, unlock()) }()

			now := time.Now()
			var failed failures
			due, err := sourcesToPull(cmd, w, args, now, &failed)
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			var pulled, unapproved []string
			var pulledSrcs []*wiki.Source
			var waiting []pendingSource
			if len(due) == 0 && len(failed) == 0 {
				fmt.Fprintln(out, "Nothing is due.")
				return nil
			}
			// Ask for every approval before pulling anything, so quitting at a
			// prompt leaves no pulled source uncommitted.
			ready := map[*wiki.Source]connector.Connector{}
			for _, s := range due {
				c, err := connector.Get(s.SourceKind)
				if err != nil {
					failed.add(cmd, s, err)
					continue
				}
				ok, err := approve(out, w, s, c)
				switch {
				case errors.Is(err, huh.ErrUserAborted):
					return err
				case err != nil:
					failed.add(cmd, s, err)
				case ok:
					ready[s] = c
				default:
					unapproved = append(unapproved, s.Name)
				}
			}
			for _, s := range due {
				c, ok := ready[s]
				if !ok {
					continue
				}
				err := w.Deliver(s, c, delivery, now)
				var needs *wiki.NeedsAgentError
				if errors.As(err, &needs) {
					waiting = append(waiting, pendingSource{s.Name, needs.Round})
					continue
				}
				if err != nil {
					failed.add(cmd, s, err)
					continue
				}
				pulled = append(pulled, s.Name)
				pulledSrcs = append(pulledSrcs, s)
			}
			if len(unapproved) > 0 {
				fmt.Fprintf(cmd.ErrOrStderr(), "Skipped %s: %s\n", strings.Join(unapproved, ", "), unapprovedHint)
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
				if deliver {
					if err := noteDelivered(pulled[0]); err != nil {
						return err
					}
				}
			}
			var agentErr error
			if len(waiting) > 0 && !deliver {
				if err := unlock(); err != nil {
					return err
				}
				waiting, agentErr = pullWithAgent(cmd, w, waiting)
			}
			switch {
			case len(waiting) > 0 && deliver:
				return printCalls(out, waiting)
			case len(waiting) == 1 && len(args) == 1:
				// A source pulled by name may not be due, and a plain --pending lists only what's due.
				fmt.Fprintf(out, "1 source needs the agent (loremd pull --pending %q): %s\n", args[0], waiting[0].Source)
			case len(waiting) == 1:
				fmt.Fprintf(out, "1 source needs the agent (loremd pull --pending): %s\n", waiting[0].Source)
			case len(waiting) > 1:
				var names []string
				for _, p := range waiting {
					names = append(names, p.Source)
				}
				fmt.Fprintf(out, "%d sources need the agent (loremd pull --pending): %s\n", len(waiting), strings.Join(names, ", "))
			}
			if len(failed) > 0 && deliver {
				return fmt.Errorf("%s wasn't pulled", failed[0])
			}
			return errors.Join(agentErr, failed.err())
		},
	}
	cmd.Flags().BoolVar(&force, "force", false, "remove another holder's lock first, printing whose it was")
	cmd.Flags().BoolVar(&pending, "pending", false, "print the calls the agent must make, as JSON, and change nothing")
	cmd.Flags().BoolVar(&deliver, "deliver", false, "finish pulling a source with the results of the agent's calls, as JSON on stdin")
	cmd.MarkFlagsMutuallyExclusive("pending", "deliver")
	return cmd
}

// failures names the sources that failed in one pull.
type failures []string

func (f *failures) add(cmd *cobra.Command, s *wiki.Source, err error) {
	fmt.Fprintf(cmd.ErrOrStderr(), "%s: %v\n", s.Name, err)
	*f = append(*f, s.Name)
}

func (f failures) err() error {
	if len(f) == 0 {
		return nil
	}
	return fmt.Errorf("%d source(s) failed and will be retried next time: %s", len(f), strings.Join(f, ", "))
}

// sourcesToPull is the source named in args, due or not, or else every source that's due.
func sourcesToPull(cmd *cobra.Command, w *wiki.Wiki, args []string, now time.Time, failed *failures) ([]*wiki.Source, error) {
	srcs, err := w.Sources()
	if err != nil {
		return nil, err
	}
	if len(args) == 1 {
		s, err := findSource(srcs, args[0])
		if err != nil {
			return nil, err
		}
		srcs = []*wiki.Source{s}
	}
	var due []*wiki.Source
	for _, s := range srcs {
		isDue, err := s.Due(now)
		if err != nil {
			failed.add(cmd, s, err)
		} else if isDue || len(args) == 1 {
			due = append(due, s)
		}
	}
	return due, nil
}

// pendingSource is a source waiting for the agent, as --pending prints it.
type pendingSource struct {
	Source string `json:"source"`
	connector.Round
}

// printPending asks the connectors again which calls they need. The same target
// and pull record give the same calls, so nothing pending is ever stored.
func printPending(cmd *cobra.Command, w *wiki.Wiki, args []string) error {
	var failed failures
	due, err := sourcesToPull(cmd, w, args, time.Now(), &failed)
	if err != nil {
		return err
	}
	waiting := []pendingSource{}
	for _, s := range due {
		if connector.BuiltIn(s.SourceKind) {
			continue // never needs the agent, so don't pull it just to find out
		}
		c, err := connector.Get(s.SourceKind)
		if err != nil {
			failed.add(cmd, s, err)
			continue
		}
		round, err := w.Pending(s, c)
		if err != nil {
			failed.add(cmd, s, err)
		} else if round != nil {
			waiting = append(waiting, pendingSource{s.Name, *round})
		}
	}
	return errors.Join(printCalls(cmd.OutOrStdout(), waiting), failed.err())
}

func printCalls(out io.Writer, waiting []pendingSource) error {
	enc := json.NewEncoder(out)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	return enc.Encode(waiting)
}

func readDelivery(in io.Reader) (connector.Delivery, error) {
	var d connector.Delivery
	b, err := io.ReadAll(in)
	if err != nil {
		return d, err
	}
	const shape = `{"results": [{"tool": ..., "arguments": {...}, "result": ...}], "state": ...}`
	if err := json.Unmarshal(b, &d); err != nil {
		return d, fmt.Errorf("the results on stdin must be JSON like %s: %w", shape, err)
	}
	if len(d.Results) == 0 {
		return d, fmt.Errorf("no results on stdin; pipe JSON like %s", shape)
	}
	for i, r := range d.Results {
		if r.Tool == "" || r.Result == nil {
			return d, fmt.Errorf("result %d needs both \"tool\" and \"result\"", i+1)
		}
	}
	return d, nil
}

// findSource finds a source by name, ignoring case.
func findSource(srcs []*wiki.Source, name string) (*wiki.Source, error) {
	i := slices.IndexFunc(srcs, func(s *wiki.Source) bool { return strings.EqualFold(s.Name, name) })
	if i < 0 {
		return nil, fmt.Errorf("no source named %q", name)
	}
	return srcs[i], nil
}
