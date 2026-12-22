package wiki

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Commit rebuilds index.md, appends a log.md entry listing the pages changed and
// makes one git commit of everything in the working tree. The caller holds the lock.
// It returns false when there's nothing to commit.
func (w *Wiki) Commit(op, title string) ([]Change, bool, error) {
	if err := w.RebuildIndex(); err != nil {
		return nil, false, err
	}
	status, err := w.git("status", "--porcelain=v1", "-z", "--untracked-files=all", "--no-renames")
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
	newLog := append(slices.Clip(oldLog), logEntry(time.Now(), op, title, changes)...)
	if err := os.WriteFile(logPath, newLog, 0o644); err != nil {
		return nil, false, err
	}
	if _, err := w.git("add", "--all"); err == nil {
		_, err = w.git("commit", "-q", "-m", op+" | "+title)
	}
	if err != nil {
		// Undo the log entry so a retry doesn't append it twice.
		os.WriteFile(logPath, oldLog, 0o644)
		return nil, false, err
	}
	return changes, true, nil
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
	slices.SortFunc(changes, func(a, b Change) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	return changes
}
