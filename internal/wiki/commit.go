package wiki

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Commit rebuilds index.md, appends a log.md entry listing the pages changed and
// makes one git commit of everything in the wiki's folder. The caller holds the lock.
// Ignore rules apply, except to what a pull wrote for the pulled sources.
// It returns false when there's nothing to commit.
func (w *Wiki) Commit(op, title string, pulled ...*Source) ([]Change, bool, error) {
	if err := w.RebuildIndex(); err != nil {
		return nil, false, err
	}
	// Stage these before reading the status, which leaves out ignored files.
	for _, s := range pulled {
		if err := w.stagePulled(s); err != nil {
			return nil, false, err
		}
	}
	status, err := w.status(".")
	if err != nil {
		return nil, false, err
	}
	if status == "" {
		return nil, false, nil
	}
	changes := pageChanges(status)

	logPath := filepath.Join(w.Root, "log.md")
	oldLog, err := os.ReadFile(logPath)
	if err != nil {
		return nil, false, err
	}
	newLog := append(slices.Clip(oldLog), w.logEntry(time.Now(), op, title, changes)...)
	if err := os.WriteFile(logPath, newLog, 0o644); err != nil {
		return nil, false, err
	}
	if err := w.commit(commitMessage(op, title)); err != nil {
		// Undo the log entry so a retry doesn't append it twice.
		return nil, false, errors.Join(err, os.WriteFile(logPath, oldLog, 0o644))
	}
	return changes, true, nil
}

// commit stages and commits the wiki's folder, leaving the rest of an enclosing
// repo as it was. That repo's hooks run, and may add more.
func (w *Wiki) commit(message string) error {
	prefix, err := w.prefix()
	if err != nil {
		return err
	}
	if prefix != "" {
		// A commit now would conclude the merge or cherry-pick with only part of it resolved by us.
		for head, op := range map[string]string{"MERGE_HEAD": "merge", "CHERRY_PICK_HEAD": "cherry-pick"} {
			if _, err := w.git("rev-parse", "-q", "--verify", head); err == nil {
				return fmt.Errorf("a %s is in progress in the enclosing repo; finish it first (the wiki's edits are left in place)", op)
			}
		}
	}
	// A dotfile dropped into raw/ stays where it is, uncommitted. A pull's are staged already.
	others, err := w.untracked()
	if err != nil {
		return err
	}
	if _, err := w.git("add", "--all", "--", "."); err != nil {
		return err
	}
	if stray := slices.DeleteFunc(others, func(p string) bool { return !dotRaw(p) }); len(stray) > 0 {
		if _, err := w.git(append([]string{"rm", "--cached", "-q", "--"}, stray...)...); err != nil {
			return err
		}
	}
	if prefix != "" {
		return w.commitFolder(message)
	}
	_, err = w.git("commit", "-q", "-m", message)
	return err
}

// commitFolder commits what's staged in the wiki's folder and nothing else, from a
// temporary index: HEAD, with the folder's entries taken from the real one.
// `git commit -- .` would fail on a file that became a folder.
func (w *Wiki) commitFolder(message string) error {
	staged, err := w.git("ls-files", "-s", "-z", "--full-name", "--", ".")
	if err != nil {
		return err
	}
	tmp, err := os.MkdirTemp("", "loremd-index-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	env := []string{"GIT_INDEX_FILE=" + filepath.Join(tmp, "index")}
	// A repo with no commit yet starts from an empty index.
	if _, err := w.git("rev-parse", "-q", "--verify", "HEAD"); err == nil {
		if _, err := w.gitWith(env, "", "read-tree", "HEAD"); err != nil {
			return err
		}
	}
	if _, err := w.gitWith(env, "", "rm", "--cached", "-r", "-f", "-q", "--ignore-unmatch", "--", "."); err != nil {
		return err
	}
	if _, err := w.gitWith(env, staged, "update-index", "-z", "--index-info"); err != nil {
		return err
	}
	_, err = w.gitWith(env, "", "commit", "-q", "-m", message)
	return err
}

// prefix is the wiki's folder within its repo, ending in /, or "" for a repo of its own.
func (w *Wiki) prefix() (string, error) {
	out, err := w.git("rev-parse", "--show-prefix")
	return strings.TrimSuffix(out, "\n"), err
}

// status is `git status --porcelain=v1 -z` of path within the wiki, with the
// paths it lists made relative to the wiki's folder.
func (w *Wiki) status(path string) (string, error) {
	prefix, err := w.prefix()
	if err != nil {
		return "", err
	}
	out, err := w.git("status", "--porcelain=v1", "-z", "--untracked-files=all", "--no-renames", "--", path)
	if err != nil || out == "" {
		return "", err
	}
	var entries []string
	for _, e := range strings.Split(strings.TrimSuffix(out, "\x00"), "\x00") {
		p := strings.TrimPrefix(e[3:], prefix)
		if e[:2] == "??" && dotRaw(p) {
			continue // never committed, so not a change
		}
		entries = append(entries, e[:3]+p)
	}
	if len(entries) == 0 {
		return "", nil
	}
	return strings.Join(entries, "\x00") + "\x00", nil
}

// Snapshot is the last commit and the uncommitted changes, for telling whether an
// agent did anything. A further edit to a file that was already untracked doesn't show.
func (w *Wiki) Snapshot() (head, changes string, err error) {
	if head, err = w.git("rev-list", "-1", "HEAD", "--", "."); err != nil {
		return "", "", err
	}
	status, err := w.status(".")
	if err != nil {
		return "", "", err
	}
	diff, err := w.git("diff", "HEAD", "--", ".")
	return head, status + diff, err
}

// stagePulled stages a source's summary page and raw folder whatever the ignore
// rules say: a .gitignore pulled from upstream applies inside the raw folder.
func (w *Wiki) stagePulled(s *Source) error {
	raw, err := w.rawDir(s)
	if err != nil {
		return err
	}
	for _, path := range []string{s.Path, raw} {
		rel, err := filepath.Rel(w.Root, path)
		if err != nil {
			return err
		}
		// git add fails on a path that matches no file, such as the raw folder of
		// a source with nothing in it. Without an exclude option, ls-files lists ignored files too.
		files, err := w.git("ls-files", "--cached", "--others", "--", rel)
		if err != nil {
			return err
		}
		if files == "" {
			continue
		}
		if _, err := w.git("add", "--all", "--force", "--", rel); err != nil {
			return err
		}
	}
	return nil
}

// pageChanges reads `git status --porcelain=v1 -z` and returns the pages it touches.
func pageChanges(status string) []Change {
	var changes []Change
	for _, entry := range strings.Split(strings.TrimSuffix(status, "\x00"), "\x00") {
		if len(entry) < 4 {
			continue
		}
		code, path := entry[:2], entry[3:]
		if !isPagePath(path) {
			continue
		}
		action := "updated"
		switch {
		case code == "??" || code[0] == 'A':
			action = "created"
		case strings.Contains(code, "D"):
			action = "deleted"
		}
		changes = append(changes, Change{Action: action, Name: pageName(path)})
	}
	slices.SortFunc(changes, func(a, b Change) int { return compareNames(a.Name, b.Name) })
	return changes
}
