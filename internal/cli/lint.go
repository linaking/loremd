package cli

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"charm.land/huh/v2"
	"charm.land/lipgloss/v2"
	"github.com/linaking/loremd/v2/internal/wiki"
	"github.com/spf13/cobra"
)

// lintWiki prints every problem lint finds in w and returns an error naming
// how many there were, so the command exits non-zero. It also returns the
// known uncited claims.
func lintWiki(out io.Writer, w *wiki.Wiki) ([]wiki.Problem, error) {
	problems, known, err := w.Lint()
	if err != nil {
		return nil, err
	}
	return known, printProblems(out, problems)
}

// recordUncited creates uncited.txt and commits it the way loremd commit does.
func recordUncited(cmd *cobra.Command, w *wiki.Wiki) (err error) {
	if err := w.Lock("lint"); err != nil {
		return err
	}
	defer func() { err = errors.Join(err, w.Unlock()) }()
	n, err := w.RecordUncited()
	if err != nil {
		return err
	}
	fmt.Fprintf(cmd.OutOrStdout(), "Recorded %d uncited claim(s) in %s\n", n, wiki.UncitedFile)
	return commitLocked(cmd, w, "lint", "record uncited claims")
}

func printProblems(out io.Writer, problems []wiki.Problem) error {
	printByPage(out, problems, badStyle)
	if len(problems) > 0 {
		return fmt.Errorf("lint found %d problem(s)", len(problems))
	}
	return nil
}

// printByPage prints problems, which Lint sorts by page: to a person under a
// heading for each page, and otherwise one path:line line each.
func printByPage(out io.Writer, problems []wiki.Problem, msg lipgloss.Style) {
	_, person := styled(out)
	page := ""
	for _, p := range problems {
		if !person {
			fmt.Fprintln(out, p)
			continue
		}
		if p.Path != page {
			page = p.Path
			printStyled(out, boldStyle.Render(visible(page)))
		}
		printStyled(out, fmt.Sprintf("  %4d  %s", p.Line, msg.Render(visible(p.Msg))))
	}
}

func lintCmd() *cobra.Command {
	var llm, print, uncited, record bool
	cmd := &cobra.Command{
		Use:   "lint",
		Short: "Check citations, links, parents, orphans and page names; --llm adds the health check",
		Long: `Check the wiki without an LLM: citations, links, parents, orphans and page names.

With --llm, the agent then runs the health check: it looks for contradictions, stale
claims and missing cross-references, and reports them without changing the wiki. Only
the checks that need no LLM decide the exit status.

To adopt a wiki written before every claim needed a citation, --record-uncited
records its uncited claims in ` + wiki.UncitedFile + ` and commits it. Lint doesn't fail on
them until their text changes, and loremd commit drops each one once it's cited or gone.

At a terminal, lint with none of these flags offers them after its results.` + agentHelp,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if print && !llm {
				return errors.New("--print goes with --llm; without it there is nothing for an agent to do")
			}
			w, err := resolve(cmd)
			if err != nil {
				return err
			}
			if record {
				return recordUncited(cmd, w)
			}
			problems, known, err := w.Lint()
			if err != nil {
				return err
			}
			if uncited {
				printByPage(cmd.OutOrStdout(), known, warnStyle)
			}
			var command, doc string
			if llm {
				if command, err = agentCommand(cmd, print); err != nil {
					return err
				}
				if doc, err = lintDocument(w, problems); err != nil {
					return err
				}
				if command == "" {
					_, err := io.WriteString(cmd.OutOrStdout(), doc)
					return err
				}
			}
			found := printProblems(cmd.OutOrStdout(), problems)
			if found == nil {
				out := cmd.OutOrStdout()
				if _, ok := styled(out); ok {
					printStyled(out, goodStyle.Render("✓ No problems found."))
				} else {
					fmt.Fprintln(out, "No problems found.")
				}
			}
			if len(known) > 0 && !uncited {
				fmt.Fprintf(cmd.OutOrStdout(), "%d known uncited claim(s) remain in %s; --uncited lists them.\n", len(known), wiki.UncitedFile)
			}
			if llm {
				return errors.Join(found, healthCheck(cmd, w, command, doc))
			}
			flags := cmd.Flags()
			if flags.Changed("llm") || flags.Changed("uncited") || flags.Changed("record-uncited") || !person() {
				return found
			}
			return offerLint(cmd, w, problems, known, found)
		},
	}
	cmd.Flags().BoolVar(&llm, "llm", false, "then have the agent look for contradictions, stale claims and missing cross-references")
	cmd.Flags().BoolVar(&print, "print", false, "with --llm, print the problems and instructions for the calling agent, even with an agent command configured")
	cmd.Flags().BoolVar(&uncited, "uncited", false, "also list the known uncited claims recorded in "+wiki.UncitedFile)
	cmd.Flags().BoolVar(&record, "record-uncited", false, "record every uncited claim in "+wiki.UncitedFile+" and commit; refuses if it exists")
	cmd.MarkFlagsMutuallyExclusive("record-uncited", "llm")
	cmd.MarkFlagsMutuallyExclusive("record-uncited", "uncited")
	return cmd
}

// healthCheck has the agent look over the wiki and prints its report.
func healthCheck(cmd *cobra.Command, w *wiki.Wiki, command, doc string) error {
	var report strings.Builder
	err := runAgent(cmd, w, command, doc, &report)
	text := printable(report.String())
	if err == nil && text == "" {
		err = errors.New("the agent gave no report")
	}
	if text != "" { // a failed agent's output may say why
		fmt.Fprintf(cmd.OutOrStdout(), "\n%s\n", text)
	}
	return err
}

// offerLint offers what lint's flags would do, leaving out what couldn't work here.
// found is the result of the checks, which decides the exit status unless the person records.
func offerLint(cmd *cobra.Command, w *wiki.Wiki, problems, known []wiki.Problem, found error) error {
	const done, health, list, record = "Done", "Run the health check", "List the known uncited claims", "Record the uncited claims"
	options := []string{done}
	uc, err := wiki.LoadUserConfig()
	if err != nil {
		return errors.Join(found, err)
	}
	if _, err := exec.LookPath("claude"); err == nil || strings.TrimSpace(uc.Agent.Command) != "" {
		options = append(options, health)
	}
	if len(known) > 0 {
		options = append(options, list)
	}
	// Recording commits, so anything else the commit would refuse rules it out.
	_, statErr := os.Stat(filepath.Join(w.Root, wiki.UncitedFile))
	cited := func(p wiki.Problem) bool { return !p.Uncited() }
	if errors.Is(statErr, fs.ErrNotExist) && len(problems) > 0 && !slices.ContainsFunc(problems, cited) && w.CheckRaw() == nil {
		options = append(options, record)
	}
	if len(options) == 1 {
		return found
	}
	choice := done
	if err := ask(question{field: picker("What next?", options, &choice)}); err != nil {
		if errors.Is(err, huh.ErrUserAborted) {
			return found
		}
		return errors.Join(found, err)
	}
	switch choice {
	case health:
		command, err := agentCommand(cmd, false)
		if err != nil {
			return errors.Join(found, err)
		}
		doc, err := lintDocument(w, problems)
		if err != nil {
			return errors.Join(found, err)
		}
		if command == "" {
			_, err := io.WriteString(cmd.OutOrStdout(), doc)
			return errors.Join(found, err)
		}
		return errors.Join(found, healthCheck(cmd, w, command, doc))
	case list:
		printByPage(cmd.OutOrStdout(), known, warnStyle)
	case record:
		return recordUncited(cmd, w)
	}
	return found
}

// lintDocument is the document the health check gives the agent, with what the
// deterministic checks found as its input.
func lintDocument(w *wiki.Wiki, problems []wiki.Problem) (string, error) {
	var b strings.Builder
	fmt.Fprintf(&b, "# Lint\n\nThe wiki is at %s\n\n", visible(w.Root))
	if len(problems) == 0 {
		b.WriteString("The deterministic checks found no problems.\n")
	} else {
		fmt.Fprintf(&b, "The deterministic checks found %d problem(s):\n\n", len(problems))
	}
	for _, p := range problems {
		fmt.Fprintf(&b, "- %s\n", visible(p.String()))
	}
	return agentDocument(w, b.String(), lintDoc)
}
