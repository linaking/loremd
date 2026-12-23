package wiki

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Todo is an open checkbox, `- [ ]`, on a page (architecture decision 11).
type Todo struct {
	Path string // wiki-relative, slash-separated
	Line int    // 1-based
	Text string // after the checkbox
}

func (t Todo) String() string { return fmt.Sprintf("%s:%d: %s", t.Path, t.Line, t.Text) }

// Todos lists every open todo in the wiki, sorted by file, then line. Those
// under ## Conflicts are todos like any other (decision 21).
func (w *Wiki) Todos() ([]Todo, error) {
	pages, err := w.pages()
	if err != nil {
		return nil, err
	}
	var todos []Todo
	for _, pg := range pages {
		rel, err := filepath.Rel(w.Root, pg.path)
		if err != nil {
			return nil, err
		}
		lines, bodyStart, err := readBody(pg.path)
		if err != nil {
			return nil, err
		}
		for _, bl := range parse(lines, bodyStart).blocks {
			if text, open := strings.CutPrefix(bl.text, "[ ]"); open {
				todos = append(todos, Todo{filepath.ToSlash(rel), bl.line, strings.TrimSpace(text)})
			}
		}
	}
	slices.SortFunc(todos, func(a, b Todo) int {
		if c := strings.Compare(a.Path, b.Path); c != 0 {
			return c
		}
		return a.Line - b.Line
	})
	return todos, nil
}

// Done marks open todos done, changing `- [ ]` to `- [x]`, or changes nothing if one
// of them isn't open. Only Path and Line of at are read. Path is the wiki-relative
// path Todos gives, or the page's name.
func (w *Wiki) Done(at ...Todo) ([]Todo, error) {
	todos, err := w.Todos()
	if err != nil {
		return nil, err
	}
	var found []Todo
	for _, a := range at {
		i := slices.IndexFunc(todos, func(t Todo) bool {
			return t.Line == a.Line && (t.Path == filepath.ToSlash(a.Path) || strings.EqualFold(pageName(t.Path), a.Path))
		})
		if i < 0 {
			return nil, fmt.Errorf("no open todo at %s:%d; run loremd todo to list them", a.Path, a.Line)
		}
		found = append(found, todos[i])
	}
	for _, t := range found {
		path := filepath.Join(w.Root, filepath.FromSlash(t.Path))
		b, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		lines := strings.Split(string(b), "\n")
		// The list marker comes before the checkbox, so the first "[ ]" is the checkbox.
		lines[t.Line-1] = strings.Replace(lines[t.Line-1], "[ ]", "[x]", 1)
		if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")), 0o644); err != nil {
			return nil, err
		}
	}
	return found, nil
}
