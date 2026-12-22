package cli

import (
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/linaking/loremd/internal/wiki"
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
			command, err := agentCommand(print)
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
			return runIngest(cmd, w, command, doc.String())
		},
	}
	cmd.Flags().BoolVar(&print, "print", false, "print the batch and instructions for the calling agent, even with an agent command configured")
	cmd.Flags().BoolVar(&force, "force", false, "remove another holder's lock first, printing whose it was")
	return cmd
}

// runIngest has the agent work through the open session, then closes it. An agent that
// may run commands has often closed it already, because the document tells it to.
func runIngest(cmd *cobra.Command, w *wiki.Wiki, command, doc string) error {
	session := w.Session()
	head, changes, err := w.Snapshot()
	if err != nil {
		return errors.Join(err, w.Unlock())
	}
	runErr := runAgent(cmd, w, command, doc, cmd.OutOrStdout())
	s := w.Session()
	open := s != nil && s.String() == session.String()
	if runErr != nil {
		if !open {
			return runErr
		}
		return errors.Join(runErr, errors.New("nothing committed: edits are left in place and the batch is still pending"), w.Unlock())
	}
	newHead, newChanges, err := w.Snapshot()
	if err != nil {
		return err
	}
	switch {
	case open && newChanges == changes:
		// Committing would record the batch as ingested, and lose it.
		return errors.New("the agent changed nothing, so nothing is committed. Check that its command lets it edit the wiki. The session is still open: run loremd commit if the batch needs no changes, or loremd commit --abort to try again")
	case open:
		if err := closeSession(cmd, w, s); err != nil {
			return err
		}
	case newHead == head:
		return errors.New("the agent abandoned the session: nothing committed, and the batch is still pending")
	default:
		fmt.Fprintf(cmd.OutOrStdout(), "The agent committed its changes to %s\n", w.Root)
	}
	items, _, err := w.NextBatch()
	if len(items) > 0 {
		fmt.Fprintln(cmd.OutOrStdout(), "More raw sources are pending. Run loremd ingest again for the next batch.")
	}
	return err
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
	return agentDocument(w, b.String(), ingestDoc)
}
