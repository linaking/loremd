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
	var force, print, plan bool
	var from string
	cmd := &cobra.Command{
		Use:   "ingest",
		Short: "Turn the next batch of pending raw sources into pages",
		Long: `Turn the next batch of pending raw sources into pages, in one session.

The agent edits the wiki's pages, then the session closes: loremd lints and commits.
When loremd runs the agent, it closes the session itself. In print mode the agent runs
loremd commit. An open session holds the wiki's lock. loremd commit --abort abandons it.

A new file or folder saved in raw/ becomes a source first: it's moved to its own
raw folder, gets a summary page and is committed. Each top-level entry is one source.
It must hold only UTF-8 text files; dotfiles and ignored files are left alone.

--plan lists the pending batches without opening a session. --from starts the batch at
a source's first pending file, or at one of its raw files, instead of the first one.` + agentHelp,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			w, err := resolve(cmd)
			if err != nil {
				return err
			}
			if plan {
				return printPlan(cmd.OutOrStdout(), w)
			}
			// With nothing pending there's no agent to ask for. openIngest reports an error here again.
			next, err := w.NextBatch(from)
			command, err := agentCommand(cmd, print || err != nil || len(next.Items) == 0)
			if err != nil {
				return err
			}
			if err := lock(cmd, w, "ingest", force); err != nil {
				return err
			}
			var doc strings.Builder
			opened, err := openIngest(&doc, cmd.ErrOrStderr(), w, from)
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
			next, err = w.NextBatch("")
			if len(next.Items) > 0 {
				fmt.Fprintln(cmd.OutOrStdout(), "More raw sources are pending. Run loremd ingest again for the next batch.")
			}
			return err
		},
	}
	cmd.Flags().BoolVar(&print, "print", false, "print the instructions and what to read for the calling agent, even with an agent command configured")
	cmd.Flags().BoolVar(&force, "force", false, "remove another holder's lock first, printing whose it was")
	cmd.Flags().BoolVar(&plan, "plan", false, "list the pending batches and change nothing")
	cmd.Flags().StringVar(&from, "from", "", "start the batch at `<source>[:<raw path>]`")
	cmd.MarkFlagsMutuallyExclusive("plan", "from")
	cmd.MarkFlagsMutuallyExclusive("plan", "force")
	return cmd
}

// printPlan lists the batches successive sessions would open, with where to start each.
func printPlan(out io.Writer, w *wiki.Wiki) error {
	plan, err := w.Plan("")
	if err != nil {
		return err
	}
	var b strings.Builder
	if len(plan) == 0 {
		b.WriteString("Nothing is pending.\n")
	}
	for i, next := range plan {
		first := next.Items[0]
		// Only a split file can open two batches, and --from always takes its next pending part.
		if i > 0 && plan[i-1].Items[0].Path == first.Path {
			fmt.Fprintf(&b, "Batch %d: follows batch %d, the same file\n", i+1, i)
		} else {
			start := first.Source.Name + ":" + strings.TrimPrefix(first.Path, first.Source.Raw+"/")
			fmt.Fprintf(&b, "Batch %d: --from %s\n", i+1, shellQuote(visible(start)))
		}
		items := next.Items
		for _, batch := range next.Batches {
			var size int64
			var lines int
			for _, it := range items[:len(batch.Files)] {
				size += it.Size
				if it.Status != "deleted" {
					lines += it.End - it.Line + 1
				}
			}
			items = items[len(batch.Files):]
			files := visible(batch.Files[0])
			if n := len(batch.Files); n > 1 {
				files += " to " + visible(batch.Files[n-1])
			}
			fmt.Fprintf(&b, "- %s: %s (%d file(s), %d bytes, %d line(s))\n", visible(batch.Source), files, len(batch.Files), size, lines)
		}
	}
	_, err = io.WriteString(out, b.String())
	return err
}

// openIngest adopts what was dropped into raw/, records the next batch in the lock
// and prints it. It returns false when nothing is pending. The caller holds the lock.
func openIngest(out, notes io.Writer, w *wiki.Wiki, from string) (bool, error) {
	// A bad --from fails here, before anything is moved.
	if _, err := w.NextBatch(from); err != nil {
		return false, err
	}
	adopted, err := w.Adopt()
	if err != nil {
		return false, err
	}
	for _, s := range adopted {
		fmt.Fprintf(notes, "Added %s from a file in raw/, now in %s\n", visible(s.Name), visible(s.Raw))
	}
	next, err := w.NextBatch(from)
	if err != nil {
		return false, err
	}
	if len(next.Items) == 0 {
		_, err := fmt.Fprintln(out, "Nothing is pending.")
		return false, err
	}
	doc, err := ingestDocument(w, next.Items)
	if err != nil {
		return false, err
	}
	var names []string
	for _, b := range next.Batches {
		names = append(names, b.Source)
	}
	if err := w.OpenSession(strings.Join(names, ", "), next.Batches); err != nil {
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
