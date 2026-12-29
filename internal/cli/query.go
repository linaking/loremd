package cli

import (
	"errors"
	"fmt"
	"github.com/linaking/loremd/v2/internal/markdown"
	"github.com/linaking/loremd/v2/internal/ops"
	"io"
	"slices"
	"strings"
	"time"

	"charm.land/huh/v2"
	"github.com/linaking/loremd/v2/internal/wiki"
	"github.com/spf13/cobra"
)

func queryCmd() *cobra.Command {
	var print bool
	cmd := &cobra.Command{
		Use:   "query [question]",
		Short: "Answer a question from the wiki, citing pages",
		Long: `Answer a question from the wiki, citing pages.

When loremd runs the agent, it keeps the last 20 answers, and loremd file files one
as a page.` + agentHelp,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			w, err := resolve(cmd)
			if err != nil {
				return err
			}
			question, err := arg(args, 0, "the question", func() (string, error) { return askString("Question", "") })
			if err != nil {
				return err
			}
			if question = strings.TrimSpace(question); question == "" {
				return errors.New("the question is empty")
			}
			command, err := agentCommand(cmd, print)
			if err != nil {
				return err
			}
			doc, err := ops.QueryDocument(w, question)
			if err != nil {
				return err
			}
			if command == "" {
				_, err := io.WriteString(cmd.OutOrStdout(), doc)
				return err
			}
			return runQuery(cmd, w, command, question, doc)
		},
	}
	cmd.Flags().BoolVar(&print, "print", false, "print the question and instructions for the calling agent, even with an agent command configured")
	return cmd
}

// runQuery has the agent answer, shows and keeps the answer, and at a terminal offers to file it.
func runQuery(cmd *cobra.Command, w *wiki.Wiki, command, question, doc string) error {
	var out strings.Builder
	if err := runAgent(cmd, w, command, doc, &out); err != nil {
		// Whatever it printed may say why, such as a login that expired.
		return errors.Join(err, errors.New(printable(out.String())))
	}
	text := printable(out.String())
	if text == "" {
		return errors.New("the agent gave no answer")
	}
	printAnswer(cmd.OutOrStdout(), text)
	a, err := w.KeepAnswer(question, text, time.Now())
	if err != nil {
		return err
	}
	cited, err := w.PagesCited(text)
	if err != nil {
		return err
	}
	// An answer that cites no page, such as "the wiki doesn't answer this", can't be filed.
	if len(cited) > 0 {
		if err := offerFile(cmd, w, a); err != nil {
			return err
		}
	}
	return offerIngest(cmd, w, text)
}

// printAnswer renders an answer for a person, and gives agents and pipes its Markdown.
func printAnswer(w io.Writer, answer string) {
	if width, ok := styled(w); ok {
		if out, err := markdown.Render(answer, width); err == nil {
			printStyled(w, out)
			return
		}
	}
	fmt.Fprintln(w, answer)
}

// offerFile asks a person whether to file a, or else says how to later.
func offerFile(cmd *cobra.Command, w *wiki.Wiki, a *wiki.Answer) error {
	if interactive() {
		ok, err := askConfirm("File this answer as a page?")
		if err != nil && !errors.Is(err, huh.ErrUserAborted) {
			return err
		}
		if ok {
			return fileAnswer(cmd, w, a, "", "")
		}
	}
	fmt.Fprintf(cmd.ErrOrStderr(), "\nTo file this answer as a page later: loremd file %s\n", a.ID)
	return nil
}

// offerIngest asks a person the question the answer ends a gap with, which the agent
// loremd ran can't hear the reply to. On a yes it runs add, then ingest.
func offerIngest(cmd *cobra.Command, w *wiki.Wiki, answer string) error {
	for _, link := range ops.OfferedLinks(w, answer) {
		if !interactive() {
			fmt.Fprintf(cmd.ErrOrStderr(), "\nTo add that page: loremd add url '%s', then loremd ingest\n", strings.ReplaceAll(link, "'", "%27"))
			continue
		}
		ok, err := askConfirm(fmt.Sprintf("Add %s as a source and ingest it?", visible(link)))
		if errors.Is(err, huh.ErrUserAborted) {
			return nil
		}
		if err != nil {
			return err
		}
		if !ok {
			continue
		}
		if err := runLoremd(cmd, "add", "url", "--index=false", "--wiki", w.Root, "--", link); err != nil {
			return err
		}
		srcs, err := w.Sources()
		if err != nil {
			return err
		}
		// add can end without a page to ingest, such as when its preview is declined.
		if slices.ContainsFunc(srcs, func(s *wiki.Source) bool { return s.Target == link && s.Pulled != "" }) {
			return runLoremd(cmd, "ingest", "--wiki", w.Root)
		}
	}
	return nil
}

// runLoremd runs another loremd command in this process, as if the person had typed it.
func runLoremd(cmd *cobra.Command, args ...string) error {
	debug, _ := cmd.Flags().GetBool("debug")
	root := NewRoot()
	root.SilenceErrors = true // the caller's command reports it
	root.SetArgs(append([]string{fmt.Sprintf("--debug=%t", debug)}, args...))
	root.SetIn(cmd.InOrStdin())
	root.SetOut(cmd.OutOrStdout())
	root.SetErr(cmd.ErrOrStderr())
	return root.Execute()
}

func fileCmd() *cobra.Command {
	var name, kind string
	cmd := &cobra.Command{
		Use:   "file [answer]",
		Short: "File a kept query answer as a page that cites the pages it came from, and commit",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			w, err := resolve(cmd)
			if err != nil {
				return err
			}
			answers, err := w.Answers()
			if err != nil {
				return err
			}
			if len(answers) == 0 {
				return errors.New("no answers are kept; loremd query keeps the ones an agent command gives")
			}
			labels := make([]string, len(answers))
			for i, a := range answers {
				labels[i] = a.ID + "  " + visible(oneLine(a.Question))
			}
			if len(args) == 0 && !interactive() {
				return fmt.Errorf("%w; the kept answers are:\n%s", missing("the answer"), strings.Join(labels, "\n"))
			}
			id, err := arg(args, 0, "the answer", func() (string, error) {
				picked, err := askSelect("File which answer?", labels)
				id, _, _ := strings.Cut(picked, " ")
				return id, err
			})
			if err != nil {
				return err
			}
			i := slices.IndexFunc(answers, func(a *wiki.Answer) bool { return a.ID == id })
			if i < 0 {
				return fmt.Errorf("no kept answer %q; the kept answers are:\n%s", id, strings.Join(labels, "\n"))
			}
			return fileAnswer(cmd, w, answers[i], name, kind)
		},
	}
	cmd.Flags().StringVar(&name, "name", "", "the new page's title, without its page kind's abbreviation (default: taken from the question)")
	cmd.Flags().StringVar(&kind, "kind", "", "the new page's page kind (default: synthesis)")
	return cmd
}

// fileAnswer files a as a page and commits it the way loremd commit does. An empty
// title or kind is asked for at a terminal or gets its default.
func fileAnswer(cmd *cobra.Command, w *wiki.Wiki, a *wiki.Answer, title, kind string) (err error) {
	kinds := ops.AnswerKinds(w)
	if kind == "" {
		kind = "synthesis" // Karpathy's kind for a conclusion drawn across pages; a wiki may have dropped it
		if !slices.Contains(kinds, kind) {
			if !interactive() {
				return missing("--kind, one of " + strings.Join(kinds, ", "))
			}
			if kind, err = askSelect("Page kind", kinds); err != nil {
				return err
			}
		} else if person() {
			if err := ask(question{field: picker("Page kind", kinds, &kind)}); err != nil {
				return err
			}
		}
	}
	if !slices.Contains(kinds, kind) {
		return fmt.Errorf("%q isn't a page kind an answer can have; want one of %s", kind, strings.Join(kinds, ", "))
	}
	if title == "" {
		title = ops.QuestionTitle(a.Question)
		if interactive() {
			if title, err = askString("Page title", title); err != nil {
				return err
			}
		}
	}
	if title, err = freeTitle(w, kind, title); err != nil {
		return err
	}

	c, err := ops.File(w, a, title, kind)
	return reportCommit(cmd, w, c, err)
}
