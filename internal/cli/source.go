package cli

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"charm.land/huh/v2"
	"charm.land/lipgloss/v2/tree"
	"github.com/charmbracelet/x/ansi"
	"github.com/linaking/loremd/v2/internal/connector"
	"github.com/linaking/loremd/v2/internal/wiki"
	"github.com/spf13/cobra"
)

func addCmd() *cobra.Command {
	var title, every, branch, description string
	var once, proposed, yes, force, print, track, index bool
	cmd := &cobra.Command{
		Use:   "add [source-kind] [target]",
		Short: "Preview a source, confirm, write its summary page and pull it",
		Long: `Preview a source, confirm, write its summary page and pull it.

loremd connectors lists the source kinds. For docs with no git or markdown source,
the url kind reads one web page as markdown:

  loremd add url https://example.com/docs/ --every 4w

At a terminal, leaving the target of a file or git source empty opens a picker.

A person approves each host once on this machine, and nothing is requested before.

With --index, a url source is a link index such as an llms.txt. It's pulled like any
source but never ingested: a query the wiki can't answer follows its links to the
page to ingest.

  loremd add url https://example.com/llms.txt --index --every 4w`,
		Args: cobra.MaximumNArgs(2),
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
			if interactive() {
				if args, err = askAdd(cmd, args, &every, &branch, &track, &proposed); err != nil {
					return err
				}
				if len(args) > 1 && args[0] == "url" && !cmd.Flags().Changed("index") {
					if index, err = askIndex(args[1]); err != nil {
						return err
					}
				}
			}
			if len(args) < 1 {
				return missing("the source kind")
			}
			sourceKind := args[0]
			c, err := connector.Get(sourceKind)
			if err != nil {
				return err
			}
			if held, ok := c.(io.Closer); ok {
				defer func() { err = errors.Join(err, held.Close()) }()
			}
			if len(args) < 2 {
				return missing("the target")
			}
			target := args[1]
			if index && sourceKind != "url" {
				return errors.New("--index is only for a url source")
			}
			if description != "" && !index {
				return errors.New("--description needs --index; ingest writes every other source's")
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
			printPreview(out, p)
			if !cmd.Flags().Changed("name") {
				title = p.Title
				if !interactive() && wiki.ValidName(title) != nil {
					title = wiki.AsName(title)
				}
			}
			if !yes && !cmd.Flags().Changed("name") && person() {
				// A default that won't do is asked for by freeTitle, which says why.
				problem, err := titleProblem(w, wiki.SummaryPageKind, title)
				if err != nil {
					return err
				}
				if problem == "" {
					if title, err = askString("Page title", title); err != nil {
						return err
					}
				}
			}
			if title, err = freeTitle(w, wiki.SummaryPageKind, title); err != nil {
				return err
			}
			name := w.PageName(wiki.SummaryPageKind, title)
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

			src := &wiki.Source{SourceKind: sourceKind, Target: target, Interval: interval, Proposed: proposed,
				Index: index, Description: oneLine(description)}
			if err := w.AddSource(title, src); err != nil {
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
					fmt.Fprintf(out, "Added %s. It isn't pulled yet: 1 source needs the agent (loremd pull --pending --due)\n", name)
					return agentErr
				}
			}
			fmt.Fprintf(out, "Added %s and pulled it into %s\n", name, src.Raw)
			return agentErr
		},
	}
	cmd.Flags().StringVar(&title, "name", "", "the summary page's title, without its page kind's abbreviation (default: the source's title)")
	cmd.Flags().StringVar(&every, "every", "", "follow the source, pulling again every interval in days or weeks, like 7d or 4w")
	cmd.Flags().BoolVar(&once, "once", false, "a one-off source, pulled now and refreshed only on request")
	cmd.Flags().BoolVar(&proposed, "proposed", false, "the source describes a proposed change, not what exists")
	cmd.Flags().BoolVar(&track, "track", false, "for a git source that's a local checkout: follow a branch of its origin, not the files on disk")
	cmd.Flags().StringVar(&branch, "branch", "main", "the branch --track follows")
	cmd.Flags().BoolVar(&index, "index", false, "for a url source that's a link index, such as an llms.txt: pull it, but never ingest it")
	cmd.Flags().StringVar(&description, "description", "", "with --index, what the index covers (default: its title and summary)")
	cmd.Flags().BoolVar(&yes, "yes", false, "add without asking to confirm the preview")
	cmd.Flags().BoolVar(&force, "force", false, "remove another holder's lock first, printing whose it was")
	cmd.Flags().BoolVar(&print, "print", false, "print the instructions for an agent adding a source, and add nothing")
	return cmd
}

// printPreview shows what add would pull. The names in it come from the source.
func printPreview(out io.Writer, p connector.Preview) {
	_, person := styled(out)
	title, files := visible(p.Title), p.Files
	heading := fmt.Sprintf("%s would pull %d file(s):", title, len(files))
	var calls []string
	for _, c := range p.Calls {
		calls = append(calls, visible(fmt.Sprintf("%s %s", c.Tool, c.Arguments)))
	}
	if len(calls) > 0 {
		heading = fmt.Sprintf("%s needs the agent, which would start with %d call(s):", title, len(calls))
	}
	switch {
	case person && len(calls) > 0:
		printStyled(out, tree.Root(heading).Child(calls).String())
	case person:
		printStyled(out, fileTree(heading, files))
	default:
		fmt.Fprintln(out, heading)
		lines := calls
		if len(calls) == 0 {
			for _, f := range files {
				lines = append(lines, visible(f))
			}
		}
		for _, l := range lines {
			fmt.Fprintf(out, "  %s\n", l)
		}
	}
}

// askAdd asks, in one form, for what add's arguments and flags leave out before the
// preview. It returns the arguments with the source kind and target filled in.
func askAdd(cmd *cobra.Command, args []string, every, branch *string, track, proposed *bool) ([]string, error) {
	answers := make([]string, 2)
	copy(answers, args)
	kind, target := &answers[0], &answers[1]
	flags := cmd.Flags()
	var questions []question

	targetInput := input("Target", target)
	var described string
	field := &targetField{Input: targetInput, kind: kind, target: target}
	// describe checks the source kind and says in the next question what its target is.
	describe := func(k string) error {
		if k == described {
			return nil // Huh validates an answer more than once, and a connector can be slow
		}
		c, err := connector.Get(k)
		if err != nil {
			return err
		}
		d, err := c.Describe()
		if err != nil {
			return err
		}
		described = k
		title := "Target: " + d.Summary
		if !accessible() && (k == "file" || k == "git") {
			title += " (empty: browse)"
		}
		targetInput.Title(title)
		return nil
	}
	if len(args) < 1 {
		questions = append(questions, question{field: picker("Source kind", connector.SourceKinds(), kind).Validate(describe)})
	} else if err := describe(*kind); err != nil {
		return nil, err
	}
	if len(args) < 2 {
		if accessible() {
			questions = append(questions, question{field: targetInput})
		} else {
			questions = append(questions, question{field: field})
		}
	}

	var tracked string
	noBranch := func() bool {
		return flags.Changed("track") || *kind != "git" || !connector.Untracked(*target)
	}
	questions = append(questions, question{input("Branch of its origin to track (empty: read the files on disk)", &tracked), noBranch})

	if once, _ := flags.GetBool("once"); *every == "" && !once {
		*every = "once"
		questions = append(questions, question{field: intervalInput(every)})
	}
	if !flags.Changed("proposed") {
		questions = append(questions, question{field: huh.NewConfirm().Title("Does it describe a proposed change, rather than what exists?").Value(proposed)})
	}
	if err := ask(questions...); err != nil {
		return nil, cmp.Or(field.err, err)
	}
	// Going back can leave a branch typed for a target that no longer has one.
	if tracked = strings.TrimSpace(tracked); tracked != "" && !noBranch() {
		*track, *branch = true, tracked
	}
	return answers, nil
}

// askIndex asks whether a url source is a link index, offering yes for an llms.txt.
func askIndex(target string) (bool, error) {
	u, err := url.Parse(target)
	index := err == nil && path.Base(u.Path) == "llms.txt"
	err = ask(question{field: huh.NewConfirm().Title("Is it an index of links, to follow and never ingest?").Value(&index)})
	return index, err
}

func intervalInput(v *string) *huh.Input {
	return input(`Pull again every (for example 4w or 7d), or "once"`, v).Validate(func(s string) error {
		if s == "" && accessible() {
			return nil // takes the default
		}
		_, err := wiki.ParseInterval(s)
		return err
	})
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

// intervalFlag reads --every or --once. At a terminal, askAdd has filled in every when neither is given.
func intervalFlag(every string, once bool) (string, error) {
	var interval string
	switch {
	case once && every != "":
		return "", errors.New("pass --every or --once, not both")
	case once:
		interval = "once"
	case every != "":
		interval = every
	default:
		return "", missing("--every or --once")
	}
	_, err := wiki.ParseInterval(interval)
	return interval, err
}

// freeTitle returns title once a new page of kind can have it. A title that's invalid,
// or whose page name is taken, is asked for again at a terminal and fails without one:
// loremd never changes a name to get around a conflict (architecture decision 23).
func freeTitle(w *wiki.Wiki, kind, title string) (string, error) {
	for {
		problem, err := titleProblem(w, kind, title)
		if problem == "" || err != nil {
			return title, err
		}
		if !interactive() {
			return "", fmt.Errorf("%s; pass another with --name", problem)
		}
		if title, err = askString(problem+". Try another", wiki.AsName(title)); err != nil {
			return "", err
		}
	}
}

// titleProblem says why a new page of kind can't have title, or "" if it can.
func titleProblem(w *wiki.Wiki, kind, title string) (string, error) {
	if err := wiki.ValidName(title); err != nil {
		return err.Error(), nil
	}
	name := w.PageName(kind, title)
	if taken, err := w.NameTaken(name); taken || err != nil {
		return fmt.Sprintf("the name %q is taken", name), err
	}
	return "", nil
}

const unapprovedHint = "not approved on this machine. A person can approve it by running `loremd pull <source>` in a terminal."

// approve reports whether s may run on this machine, asking the person at the
// terminal if nobody has approved it yet. Without a terminal the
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
	heading := fmt.Sprintf("Approval needed: %s is a %s source, and this machine hasn't approved it.", visible(s.Name), visible(s.SourceKind))
	if width, ok := styled(out); ok {
		// Hard-wrapped here, keeping spaces, so the box never drops a character.
		box := boxStyle.Render(ansi.Hardwrap(visible(text), max(width-boxStyle.GetHorizontalFrameSize(), 1), true))
		printStyled(out, "\n"+boldStyle.Render(heading)+"\n"+box)
	} else {
		fmt.Fprintf(out, "\n%s\n\n  %s\n\n", heading, visible(text))
	}
	if ok, err := askConfirm("Approve this on this machine?"); err != nil || !ok {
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
	var due, force, pending, deliver bool
	cmd := &cobra.Command{
		Use:   "pull [source]",
		Short: "Pull what's due (--due), or pull one source now",
		Long: `Pull what's due from every source, or pull one source now, due or not:

  loremd pull --due
  loremd pull <source>

With neither, loremd asks at a terminal. Without one, or when an agent is the caller,
it's an error.

Some sources can only be reached by the agent, through MCP. At a terminal, loremd runs
your agent command to finish those (loremd ingest --help describes it). The agent must
be allowed to use the source's MCP tools: allow them in the agent command, such as
--allowedTools "Bash(loremd *)" "mcp__docs__search", or in the agent's own settings.

Without a terminal, or when an agent is the caller, a pull writes nothing for those and
counts them. The calling agent finishes them in two steps:

  loremd pull --pending <source>   prints the calls to make, as JSON (or --pending --due):
      [{"source": ..., "calls": [{"tool": ..., "arguments": {...}}], "state": ...}]
  loremd pull --deliver <source>   reads what the calls returned, as JSON on stdin:
      {"results": [{"tool": ..., "arguments": {...}, "result": ...}], "state": ...}

Hand "state" back as it was printed, if it was. --deliver either pulls the source or
prints another round of calls in the same form as --pending.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) (err error) {
			w, err := resolve(cmd)
			if err != nil {
				return err
			}
			if due && len(args) > 0 {
				return errors.New("pass --due or a source, not both")
			}
			if pending && !due && len(args) == 0 {
				return errors.New("--pending needs --due or a source")
			}
			if pending {
				return printPending(cmd, w, args)
			}
			var delivery connector.Delivery
			if deliver {
				if len(args) == 0 && interactive() && calledByAgent() {
					return errors.New("missing the source (an agent is never prompted)")
				}
				s, err := pickSource(w, args)
				if err != nil {
					return err
				}
				args = []string{s.Name}
				if interactive() {
					fmt.Fprintln(cmd.ErrOrStderr(), "Paste the results as JSON, then press Ctrl+D.")
				}
				// Read before locking, so a slow agent doesn't hold the lock.
				if delivery, err = readDelivery(cmd.InOrStdin()); err != nil {
					return err
				}
			} else if !due && len(args) == 0 {
				if args, err = askPull(w); err != nil {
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
			srcs, err := sourcesToPull(cmd, w, args, now, &failed)
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			var pulled, unapproved []string
			var pulledSrcs []*wiki.Source
			var waiting []pendingSource
			if len(srcs) == 0 && len(failed) == 0 {
				fmt.Fprintln(out, "Nothing is due.")
				return nil
			}
			// Ask for every approval before pulling anything, so quitting at a
			// prompt leaves no pulled source uncommitted.
			ready := map[*wiki.Source]connector.Connector{}
			for _, s := range srcs {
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
					unapproved = append(unapproved, visible(s.Name))
				}
			}
			for _, s := range srcs {
				c, ok := ready[s]
				if !ok {
					continue
				}
				if _, person := styled(cmd.ErrOrStderr()); person {
					fmt.Fprintf(cmd.ErrOrStderr(), "Pulling %s\n", visible(s.Name))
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
					fmt.Fprintf(out, "Pulled %s\n", visibleList(pulled))
				} else {
					fmt.Fprintf(out, "Nothing new from %s\n", visibleList(pulled))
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
				// A source pulled by name may not be due, and --pending --due lists only what's due.
				fmt.Fprintf(out, "1 source needs the agent (loremd pull --pending %q): %s\n", args[0], visible(waiting[0].Source))
			case len(waiting) == 1:
				fmt.Fprintf(out, "1 source needs the agent (loremd pull --pending --due): %s\n", visible(waiting[0].Source))
			case len(waiting) > 1:
				var names []string
				for _, p := range waiting {
					names = append(names, p.Source)
				}
				fmt.Fprintf(out, "%d sources need the agent (loremd pull --pending --due): %s\n", len(waiting), visibleList(names))
			}
			if len(failed) > 0 && deliver {
				return fmt.Errorf("%s wasn't pulled", visible(failed[0]))
			}
			return errors.Join(agentErr, failed.err())
		},
	}
	cmd.Flags().BoolVar(&due, "due", false, "pull what's due from every source")
	cmd.Flags().BoolVar(&force, "force", false, "remove another holder's lock first, printing whose it was")
	cmd.Flags().BoolVar(&pending, "pending", false, "print the calls the agent must make, as JSON, and change nothing")
	cmd.Flags().BoolVar(&deliver, "deliver", false, "finish pulling a source with the results of the agent's calls, as JSON on stdin")
	cmd.MarkFlagsMutuallyExclusive("pending", "deliver")
	cmd.MarkFlagsMutuallyExclusive("due", "deliver")
	return cmd
}

// askPull asks a person which pull they meant: the source to pull, or none for what's due.
func askPull(w *wiki.Wiki) ([]string, error) {
	if !person() {
		return nil, errors.New("say what to pull: loremd pull --due, or loremd pull <source>")
	}
	const whatsDue = "What's due"
	what, err := askSelect("Pull what?", []string{whatsDue, "One source"})
	if err != nil || what == whatsDue {
		return nil, err
	}
	s, err := pickSource(w, nil)
	if err != nil {
		return nil, err
	}
	return []string{s.Name}, nil
}

// failures names the sources that failed in one pull.
type failures []string

func (f *failures) add(cmd *cobra.Command, s *wiki.Source, err error) {
	fmt.Fprintf(cmd.ErrOrStderr(), "%s: %v\n", visible(s.Name), err)
	*f = append(*f, s.Name)
}

func (f failures) err() error {
	if len(f) == 0 {
		return nil
	}
	return fmt.Errorf("%d source(s) failed and will be retried next time: %s", len(f), visibleList(f))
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
		if s.Adopted() {
			if len(args) == 1 {
				fmt.Fprintf(cmd.ErrOrStderr(), "%s has no connector, so there's nothing to pull.\n", visible(s.Name))
			}
			continue
		}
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

// visibleList joins names for a message, each as visible shows it.
func visibleList(names []string) string {
	shown := make([]string, len(names))
	for i, n := range names {
		shown[i] = visible(n)
	}
	return strings.Join(shown, ", ")
}

// findSource finds a source by name, ignoring case.
func findSource(srcs []*wiki.Source, name string) (*wiki.Source, error) {
	i := slices.IndexFunc(srcs, func(s *wiki.Source) bool { return strings.EqualFold(s.Name, name) })
	if i < 0 {
		return nil, fmt.Errorf("no source named %q", name)
	}
	return srcs[i], nil
}
