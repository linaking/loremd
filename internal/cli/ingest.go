package cli

import (
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/linaking/loremd/v2/internal/wiki"
	"github.com/spf13/cobra"
)

func ingestCmd() *cobra.Command {
	var force, print bool
	cmd := &cobra.Command{
		Use:   "ingest",
		Short: "Turn the next batch of pending raw sources into pages",
		Long: `Turn the next batch of pending raw sources into pages, in one session.

The agent edits the wiki's pages, then the session closes: loremd lints and commits.
When loremd runs the agent, it closes the session itself. In print mode the agent runs
loremd commit. An open session holds the wiki's lock. loremd commit --abort abandons it.` + agentHelp,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			w, err := resolve(cmd)
			if err != nil {
				return err
			}
			// With nothing pending there's no agent to ask for. openIngest reports an error here again.
			items, _, err := w.NextBatch()
			command, err := agentCommand(cmd, print || err != nil || len(items) == 0)
			if err != nil {
				return err
			}
			if err := lock(cmd, w, "ingest", force); err != nil {
				return err
			}
			var doc strings.Builder
			opened, err := openIngest(&doc, w)
			if err == nil && (!opened || command == "") {
				_, err = io.WriteString(cmd.OutOrStdout(), doc.String())
			}
			if !opened || err != nil {
				return errors.Join(err, w.Unlock())
			}
			if command == "" {
				return nil
			}
			if err := runSession(cmd, w, command, doc.String()); err != nil {
				return err
			}
			items, _, err = w.NextBatch()
			if len(items) > 0 {
				fmt.Fprintln(cmd.OutOrStdout(), "More raw sources are pending. Run loremd ingest again for the next batch.")
			}
			return err
		},
	}
	cmd.Flags().BoolVar(&print, "print", false, "print the instructions and what to read for the calling agent, even with an agent command configured")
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
	var names []string
	for _, b := range batch {
		names = append(names, b.Source)
	}
	if err := w.OpenSession(strings.Join(names, ", "), batch); err != nil {
		return false, err
	}
	_, err = io.WriteString(out, doc)
	return true, err
}

// ingestDocument is the document an ingest session gives the agent, with the batch as its input.
func ingestDocument(w *wiki.Wiki, items []wiki.Item) (string, error) {
	var b strings.Builder
	fmt.Fprintf(&b, "# Batch\n\nThe wiki is at %s\n", visible(w.Root))
	for _, it := range items {
		page, err := filepath.Rel(w.Root, it.Source.Path)
		if err != nil {
			return "", err
		}
		mark := "shipped"
		if it.Source.Proposed {
			mark = "proposed"
		}
		fmt.Fprintf(&b, "\n## %s\n\n- Source: %s (%s), summary page %s\n- Status: %s\n",
			visible(it.Path), visible(w.Link(it.Source.Name)), mark, visible(filepath.ToSlash(page)), it.Status)
		switch {
		case it.Status == "deleted":
			continue
		case it.Parts > 0 && it.Part < it.Parts:
			fmt.Fprintf(&b, "- Part %d of %d: later sessions bring the rest, so don't finish the summary page yet\n", it.Part, it.Parts)
		case it.Parts > 0:
			fmt.Fprintf(&b, "- Part %d of %d, the last: finish the summary page in this session\n", it.Part, it.Parts)
		}
		// A path, never the text: a shell tool cuts long output, and the agent's file
		// tool keeps raw text apart from these instructions.
		fmt.Fprintf(&b, "- Read: lines %d-%d of %s\n", it.Line, it.End, visible(filepath.Join(w.Root, filepath.FromSlash(it.Path))))
	}
	return agentDocument(w, b.String(), ingestDoc)
}
