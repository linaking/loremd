package ops

import (
	"errors"
	"fmt"
	"strings"

	"github.com/linaking/loremd/v2/internal/wiki"
)

// Committed is what a commit did, or why lint stopped it.
type Committed struct {
	Problems []wiki.Problem // what lint found; any at all means nothing was committed
	Changes  []wiki.Change
	Done     bool
	Empty    bool // there was nothing to commit
}

// LintError says how many problems lint found, or is nil if it found none.
func LintError(problems []wiki.Problem) error {
	if len(problems) == 0 {
		return nil
	}
	return fmt.Errorf("lint found %d problem(s)", len(problems))
}

// Commit refuses raw sources changed without a pull, then lints the whole wiki and, if it passes, drops
// uncited.txt entries whose claim is cited or gone and commits once with op and title. The caller holds the lock. A failed lint leaves edits in place.
func Commit(w *wiki.Wiki, op, title string) (c Committed, err error) {
	if err := w.CheckRaw(); err != nil {
		return c, fmt.Errorf("nothing committed: %w", err)
	}
	problems, known, err := w.Lint()
	c.Problems = problems
	if err == nil {
		err = LintError(problems)
	}
	if err != nil {
		return c, fmt.Errorf("%w; nothing committed, edits left in place", err)
	}
	if err := w.PruneUncited(known); err != nil {
		return c, err
	}
	c.Changes, c.Done, err = w.Commit(op, title)
	c.Empty = err == nil && !c.Done
	return c, err
}

// CloseSession commits a session's edits, recording exactly an ingest's batch as
// ingested, and releases the lock. If anything fails the session stays open.
func CloseSession(w *wiki.Wiki, s *wiki.Lock) (c Committed, err error) {
	// Mark before linting, so lint checks citations into the files just ingested.
	undo, err := w.MarkIngested(s.Batch)
	if err == nil {
		c, err = Commit(w, s.Operation, s.Title)
	}
	if err != nil {
		return c, errors.Join(err, undo(), errors.New("the session is still open: fix this and run loremd commit again"))
	}
	return c, w.Unlock()
}

// locked runs fn holding the wiki's lock for op.
func locked(w *wiki.Wiki, op string, fn func() (Committed, error)) (c Committed, err error) {
	if err := w.Lock(op); err != nil {
		return c, err
	}
	defer func() { err = errors.Join(err, w.Unlock()) }()
	return fn()
}

// MarkDone marks todos done and commits them once, the way loremd commit does.
func MarkDone(w *wiki.Wiki, at ...wiki.Todo) (Committed, error) {
	return locked(w, "todo", func() (Committed, error) {
		done, err := w.Done(at...)
		if err != nil {
			return Committed{}, err
		}
		texts := make([]string, len(done))
		for i, t := range done {
			texts[i] = t.Text
		}
		return Commit(w, "todo", "done: "+strings.Join(texts, "; "))
	})
}

// RecordUncited creates uncited.txt and commits it the way loremd commit does.
// recorded hears how many claims it holds, before the commit is tried.
func RecordUncited(w *wiki.Wiki, recorded func(n int)) (Committed, error) {
	return locked(w, "lint", func() (Committed, error) {
		n, err := w.RecordUncited()
		if err != nil {
			return Committed{}, err
		}
		recorded(n)
		return Commit(w, "lint", "record uncited claims")
	})
}
