package ops

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/linaking/loremd/v2/internal/wiki"
)

// Ingest is an ingest session just opened. Doc is "" when nothing is pending.
type Ingest struct {
	Adopted []*wiki.Source // sources made from files dropped into raw/
	Doc     string         // the instructions and what to read, for the agent
}

// OpenIngest adopts what was dropped into raw/ and records the next batch in the
// lock. Adopted is set even when what follows fails. The caller holds the lock.
func OpenIngest(w *wiki.Wiki, from string) (in Ingest, err error) {
	// A bad from fails here, before anything is moved.
	if _, err := w.NextBatch(from); err != nil {
		return in, err
	}
	if in.Adopted, err = w.Adopt(); err != nil {
		return in, err
	}
	next, err := w.NextBatch(from)
	if err != nil || len(next.Items) == 0 {
		return in, err
	}
	doc, err := ingestDocument(w, next.Items)
	if err != nil {
		return in, err
	}
	var names []string
	for _, b := range next.Batches {
		names = append(names, b.Source)
	}
	if err := w.OpenSession(strings.Join(names, ", "), next.Batches); err != nil {
		return in, err
	}
	in.Doc = doc
	return in, nil
}

// ingestDocument is the document an ingest session gives the agent, with the batch as its input.
func ingestDocument(w *wiki.Wiki, items []wiki.Item) (string, error) {
	var b strings.Builder
	fmt.Fprintf(&b, "# Batch\n\nThe wiki is at %s\n", Visible(w.Root))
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
			Visible(it.Path), Visible(w.Link(it.Source.Name)), mark, Visible(filepath.ToSlash(page)), it.Status)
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
		fmt.Fprintf(&b, "- Read: lines %d-%d of %s\n", it.Line, it.End, Visible(filepath.Join(w.Root, filepath.FromSlash(it.Path))))
	}
	return agentDocument(w, b.String(), ingestDoc)
}
