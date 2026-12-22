package cli

import (
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/linaking/loremd/internal/wiki"
	"github.com/spf13/cobra"
)

// lintWiki prints every problem lint finds in w and returns an error naming
// how many there were, so the command exits non-zero.
func lintWiki(out io.Writer, w *wiki.Wiki) error {
	problems, err := w.Lint()
	if err != nil {
		return err
	}
	return printProblems(out, problems)
}

func printProblems(out io.Writer, problems []wiki.Problem) error {
	for _, p := range problems {
		fmt.Fprintln(out, p)
	}
	if len(problems) > 0 {
		return fmt.Errorf("lint found %d problem(s)", len(problems))
	}
	return nil
}

func lintCmd() *cobra.Command {
	var llm, print bool
	cmd := &cobra.Command{
		Use:   "lint",
		Short: "Check citations, links, parents, orphans and name clashes; --llm adds the health check",
		Long: `Check the wiki without an LLM: citations, links, parents, orphans and name clashes.

With --llm, the agent then runs the health check: it looks for contradictions, stale
claims and missing cross-references, and reports them without changing the wiki. Only
the checks that need no LLM decide the exit status.` + agentHelp,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if print && !llm {
				return errors.New("--print goes with --llm; without it there is nothing for an agent to do")
			}
			w, err := resolve(cmd)
			if err != nil {
				return err
			}
			problems, err := w.Lint()
			if err != nil {
				return err
			}
			var command, doc string
			if llm {
				if command, err = agentCommand(print); err != nil {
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
				fmt.Fprintln(cmd.OutOrStdout(), "No problems found.")
			}
			if !llm {
				return found
			}
			var report strings.Builder
			err = runAgent(cmd, w, command, doc, &report)
			text := printable(report.String())
			if err == nil && text == "" {
				err = errors.New("the agent gave no report")
			}
			if text != "" { // a failed agent's output may say why
				fmt.Fprintf(cmd.OutOrStdout(), "\n%s\n", text)
			}
			return errors.Join(found, err)
		},
	}
	cmd.Flags().BoolVar(&llm, "llm", false, "then have the agent look for contradictions, stale claims and missing cross-references")
	cmd.Flags().BoolVar(&print, "print", false, "with --llm, print the problems and instructions for the calling agent, even with an agent command configured")
	return cmd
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
