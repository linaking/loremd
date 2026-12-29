package cli

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/linaking/loremd/v2/internal/ops"
	"io"
	"net/url"
	"path"
	"strings"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	"charm.land/lipgloss/v2/tree"
	"github.com/charmbracelet/x/ansi"
	"github.com/linaking/loremd/v2/internal/connector"
	"github.com/linaking/loremd/v2/internal/tui"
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
				doc, err := ops.AddSourceDocument(w)
				if err != nil {
					return err
				}
				_, err = io.WriteString(cmd.OutOrStdout(), doc)
				return err
			}
			if len(args) < 2 && !yes && !force && appCanOpen() {
				once, _ := cmd.Flags().GetBool("once")
				flags := cmd.Flags()
				return openApp(cmd, w, tui.Start{Screen: tui.StartAdd, Add: tui.Add{
					Args: args,
					Values: ops.NewSourceValues{Every: every, Once: once, Track: track, Branch: branch, Proposed: proposed,
						Index: index, Description: description},
					Title: title, AskIndex: !flags.Changed("index"),
					TrackSet: flags.Changed("track"), ProposedSet: flags.Changed("proposed"),
				}})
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
			src, err := ops.NewSource(ops.NewSourceValues{SourceKind: sourceKind, Target: target, Every: every, Once: once,
				Track: track, Branch: branch, Proposed: proposed, Index: index, Description: description})
			if err != nil {
				return err
			}

			if err := lock(cmd, w, "add", force); err != nil {
				return err
			}
			unlock := sync.OnceValue(w.Unlock)
			defer func() { err = errors.Join(err, unlock()) }()

			p, err := c.Preview(connector.Request{Protocol: connector.Protocol, Message: "preview", Target: src.Target})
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
				problem, err := ops.TitleProblem(w, wiki.SummaryPageKind, title)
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

			if err := w.AddSource(title, src); err != nil {
				return err
			}
			approved, err := approve(out, w, src, c)
			if err != nil {
				return errors.Join(err, w.RemoveSource(src))
			}
			round, err := ops.FinishAdd(w, name, src, c, approved, time.Now())
			if err != nil {
				return err
			}
			if !approved {
				fmt.Fprintf(out, "Added %s without pulling it: %s\n", name, unapprovedHint)
				return nil
			}
			var agentErr error
			if round != nil {
				if err := unlock(); err != nil {
					return err
				}
				var left []ops.PendingSource
				left, agentErr = pullWithAgent(cmd, w, []ops.PendingSource{{Source: name, Round: *round}})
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

// addAnswers is what add's form fills in, and what's already settled for it.
type addAnswers struct {
	args                  []string // the source kind and target given
	every, branch         string
	once, track, proposed bool
	trackSet, proposedSet bool
}

// addQuestions asks for what add's arguments and flags leave out before the
// preview. finish, given the form's error, returns the arguments with the source
// kind and target filled in.
func addQuestions(a *addAnswers) (_ []question, _ *targetField, finish func(error) ([]string, error)) {
	answers := make([]string, 2)
	copy(answers, a.args)
	kind, target := &answers[0], &answers[1]
	var questions []question

	targetInput := input("Target", target)
	var described string
	field := &targetField{Input: targetInput, kind: kind, target: target, abort: func(error) tea.Cmd { return tea.Interrupt }}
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
		title := "Target: " + visible(d.Summary)
		if !accessible() && (k == "file" || k == "git") {
			title += " (empty: browse)"
		}
		targetInput.Title(title)
		return nil
	}
	var broken error
	if len(a.args) < 1 {
		questions = append(questions, question{field: picker("Source kind", connector.SourceKinds(), kind).Validate(describe)})
	} else {
		broken = describe(*kind)
	}
	if len(a.args) < 2 {
		if accessible() {
			questions = append(questions, question{field: targetInput})
		} else {
			questions = append(questions, question{field: field})
		}
	}

	var tracked string
	noBranch := func() bool {
		return a.trackSet || *kind != "git" || !connector.Untracked(*target)
	}
	questions = append(questions, question{input("Branch of its origin to track (empty: read the files on disk)", &tracked), noBranch})

	if a.every == "" && !a.once {
		a.every = "once"
		questions = append(questions, question{field: intervalInput(&a.every)})
	}
	if !a.proposedSet {
		questions = append(questions, question{field: huh.NewConfirm().Title("Does it describe a proposed change, rather than what exists?").Value(&a.proposed)})
	}
	return questions, field, func(err error) ([]string, error) {
		if err = cmp.Or(broken, field.err, err); err != nil {
			return nil, err
		}
		// Going back can leave a branch typed for a target that no longer has one.
		if tracked = strings.TrimSpace(tracked); tracked != "" && !noBranch() {
			a.track, a.branch = true, tracked
		}
		return answers, nil
	}
}

// askAdd runs add's questions at the terminal.
func askAdd(cmd *cobra.Command, args []string, every, branch *string, track, proposed *bool) ([]string, error) {
	flags := cmd.Flags()
	once, _ := flags.GetBool("once")
	a := &addAnswers{args: args, every: *every, branch: *branch, once: once, track: *track, proposed: *proposed,
		trackSet: flags.Changed("track"), proposedSet: flags.Changed("proposed")}
	questions, _, finish := addQuestions(a)
	var err error
	if len(args) == 1 {
		_, err = finish(nil) // a source kind that won't do is said before anything's asked
	}
	if err == nil {
		err = ask(questions...)
	}
	args, err = finish(err)
	*every, *branch, *track, *proposed = a.every, a.branch, a.track, a.proposed
	return args, err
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

// freeTitle returns title once a new page of kind can have it. A title that's invalid,
// or whose page name is taken, is asked for again at a terminal and fails without one:
// loremd never changes a name to get around a conflict (architecture decision 23).
func freeTitle(w *wiki.Wiki, kind, title string) (string, error) {
	for {
		problem, err := ops.TitleProblem(w, kind, title)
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
			if len(args) == 0 && !due && !pending && !deliver && !force && appCanOpen() {
				return openApp(cmd, w, tui.Start{Screen: tui.StartSources})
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
			var unapproved []string
			if len(srcs) == 0 && len(failed) == 0 {
				fmt.Fprintln(out, "Nothing is due.")
				return nil
			}
			// Ask for every approval before pulling anything, so quitting at a
			// prompt leaves no pulled source uncommitted.
			var ready []ops.Ready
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
					ready = append(ready, ops.Ready{Source: s, Connector: c})
				default:
					unapproved = append(unapproved, visible(s.Name))
				}
			}
			p, err := ops.Pull(w, ready, delivery, now, func(s *wiki.Source) {
				if _, person := styled(cmd.ErrOrStderr()); person {
					fmt.Fprintf(cmd.ErrOrStderr(), "Pulling %s\n", visible(s.Name))
				}
			}, func(s *wiki.Source, err error) { failed.add(cmd, s, err) })
			if len(unapproved) > 0 {
				fmt.Fprintf(cmd.ErrOrStderr(), "Skipped %s: %s\n", strings.Join(unapproved, ", "), unapprovedHint)
			}
			if err != nil {
				return err
			}
			waiting := p.Waiting
			if len(p.Names) > 0 {
				if p.Committed {
					fmt.Fprintf(out, "Pulled %s\n", visibleList(p.Names))
				} else {
					fmt.Fprintf(out, "Nothing new from %s\n", visibleList(p.Names))
				}
				if deliver {
					if err := ops.NoteDelivered(p.Names[0]); err != nil {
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
				return ops.WriteCalls(out, waiting)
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
	var name string
	if len(args) == 1 {
		name = args[0]
	}
	due, adopted, err := ops.Due(w, name, now, func(s *wiki.Source, err error) { failed.add(cmd, s, err) })
	if adopted != nil {
		fmt.Fprintf(cmd.ErrOrStderr(), "%s has no connector, so there's nothing to pull.\n", visible(adopted.Name))
	}
	return due, err
}

// printPending prints the calls the agent must make for what args names.
func printPending(cmd *cobra.Command, w *wiki.Wiki, args []string) error {
	var failed failures
	due, err := sourcesToPull(cmd, w, args, time.Now(), &failed)
	if err != nil {
		return err
	}
	waiting := ops.Pending(w, due, func(s *wiki.Source, err error) { failed.add(cmd, s, err) })
	return errors.Join(ops.WriteCalls(cmd.OutOrStdout(), waiting), failed.err())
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
