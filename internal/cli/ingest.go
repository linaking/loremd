package cli

import (
	_ "embed"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/linaking/loremd/internal/wiki"
	"github.com/spf13/cobra"
)

// What the agent is told ships in the binary, so it always matches this CLI (ADR 0009).
var (
	//go:embed instructions/rules.md
	rulesDoc string
	//go:embed instructions/ingest.md
	ingestDoc string
)

func ingestCmd() *cobra.Command {
	var force bool
	cmd := &cobra.Command{
		Use:   "ingest",
		Short: "Open an ingest session: print the next batch of pending raw sources for the agent",
		Long: `Open an ingest session: print the next batch of pending raw sources for the agent.

The agent edits the wiki's pages, then loremd commit closes the session. Until then
the session holds the wiki's lock. loremd commit --abort abandons it.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			w, err := resolve(cmd)
			if err != nil {
				return err
			}
			if err := lock(cmd, w, "ingest", force); err != nil {
				return err
			}
			opened, err := openIngest(cmd.OutOrStdout(), w)
			if !opened || err != nil {
				return errors.Join(err, w.Unlock())
			}
			return nil
		},
	}
	// shortcut: print mode is the only mode, so --print changes nothing until run mode exists (#11).
	cmd.Flags().Bool("print", false, "print the batch and instructions for the calling agent (the only mode so far)")
	cmd.Flags().BoolVar(&force, "force", false, "remove another holder's lock first, printing whose it was")
	return cmd
}

// openIngest records the next batch in the lock and prints it. It returns false
// when nothing is pending. The caller holds the lock.
func openIngest(out io.Writer, w *wiki.Wiki) (bool, error) {
	if err := w.CheckRaw(); err != nil {
		return false, err
	}
	items, batch, err := w.NextBatch()
	if err != nil {
		return false, err
	}
	if len(items) == 0 {
		_, err := fmt.Fprintln(out, "Nothing is pending.")
		return false, err
	}
	doc, err := ingestDocument(w, items)
	if err != nil {
		return false, err
	}
	if err := w.OpenSession(batch); err != nil {
		return false, err
	}
	_, err = io.WriteString(out, doc)
	return true, err
}

// ingestDocument is the one document an ingest session gives the agent: the rules,
// the schema, the batch and the instructions.
func ingestDocument(w *wiki.Wiki, items []wiki.Item) (string, error) {
	schema, err := w.Schema()
	if err != nil {
		return "", err
	}
	root := "'" + strings.ReplaceAll(w.Root, "'", `'\''`) + "'" // quoted for the shell
	var b strings.Builder
	fmt.Fprintf(&b, "%s\n%s\n# Batch\n\nThe wiki is at %s\n", strings.ReplaceAll(rulesDoc, "{{wiki}}", root), schema, visible(w.Root))
	for _, it := range items {
		page, err := filepath.Rel(w.Root, it.Source.Path)
		if err != nil {
			return "", err
		}
		mark := "shipped"
		if it.Source.Proposed {
			mark = "proposed"
		}
		fmt.Fprintf(&b, "\n## %s\n\n- Source: [[%s]] (%s), summary page %s\n- Status: %s\n",
			visible(it.Path), visible(it.Source.Name), mark, visible(filepath.ToSlash(page)), it.Status)
		switch {
		case it.Status == "deleted":
			continue
		case it.Parts > 0 && it.Part < it.Parts:
			fmt.Fprintf(&b, "- Part %d of %d: later sessions bring the rest, so don't finish the summary page yet\n", it.Part, it.Parts)
		case it.Parts > 0:
			fmt.Fprintf(&b, "- Part %d of %d, the last: finish the summary page in this session\n", it.Part, it.Parts)
		}
		b.WriteString("\n")
		// The number is the line to cite. It also marks each line as data: no raw
		// content can start a line of its own and pass for part of this document.
		n := it.Line
		for line := range strings.Lines(it.Text) {
			fmt.Fprintf(&b, "%d| %s\n", n, strings.ReplaceAll(strings.TrimRight(line, "\r\n"), "\r", " "))
			n++
		}
	}
	fmt.Fprintf(&b, "\n%s", strings.ReplaceAll(ingestDoc, "{{wiki}}", root))
	return b.String(), nil
}
