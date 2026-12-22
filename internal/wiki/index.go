package wiki

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// Files at the wiki root that are not pages.
var specialFiles = []string{"index.md", "log.md", "schema.md"}

type page struct {
	Name        string
	Kind        string `yaml:"kind"`
	Description string `yaml:"description"`
}

// isPagePath reports whether a wiki-relative, slash-separated path is a page.
func isPagePath(rel string) bool {
	if !strings.HasSuffix(rel, ".md") || slices.Contains(specialFiles, rel) {
		return false
	}
	first, _, _ := strings.Cut(rel, "/")
	return first != "raw" && !strings.HasPrefix(first, ".")
}

func pageName(rel string) string {
	return strings.TrimSuffix(filepath.Base(rel), ".md")
}

func (w *Wiki) pages() ([]page, error) {
	var pages []page
	err := filepath.WalkDir(w.Root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(w.Root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if rel != "." && (rel == "raw" || strings.HasPrefix(d.Name(), ".")) {
				return filepath.SkipDir
			}
			return nil
		}
		if !isPagePath(rel) {
			return nil
		}
		p := page{Name: pageName(rel)}
		if err := readFrontmatter(path, &p); err != nil {
			return fmt.Errorf("%s: %w", rel, err)
		}
		pages = append(pages, p)
		return nil
	})
	return pages, err
}

func readFrontmatter(path string, into any) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	b = bytes.ReplaceAll(b, []byte("\r\n"), []byte("\n"))
	rest, ok := bytes.CutPrefix(b, []byte("---\n"))
	if !ok {
		return nil
	}
	fm, _, ok := bytes.Cut(rest, []byte("\n---\n"))
	if !ok {
		return fmt.Errorf("frontmatter has no closing ---")
	}
	if err := yaml.Unmarshal(fm, into); err != nil {
		return fmt.Errorf("frontmatter: %w", err)
	}
	return nil
}

// RebuildIndex writes index.md from page frontmatter, grouped by kind.
// It holds no dates, so an unchanged wiki rebuilds byte-identical.
func (w *Wiki) RebuildIndex() error {
	pages, err := w.pages()
	if err != nil {
		return err
	}
	byKind := map[string][]page{}
	for _, p := range pages {
		byKind[p.Kind] = append(byKind[p.Kind], p)
	}
	// Schema kinds in schema order, then unknown kinds by name, then pages with no kind.
	var order []string
	for _, k := range w.Config.Kinds {
		order = append(order, k.Name)
	}
	var unknown []string
	for k := range byKind {
		if k != "" && !slices.Contains(order, k) {
			unknown = append(unknown, k)
		}
	}
	slices.Sort(unknown)
	order = append(append(order, unknown...), "")

	var b strings.Builder
	b.WriteString("# Index\n")
	for _, kind := range order {
		ps := byKind[kind]
		if len(ps) == 0 {
			continue
		}
		slices.SortFunc(ps, func(a, b page) int {
			if c := strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)); c != 0 {
				return c
			}
			return strings.Compare(a.Name, b.Name)
		})
		heading := kind
		if heading == "" {
			heading = "(no kind)"
		}
		fmt.Fprintf(&b, "\n## %s\n\n", heading)
		for _, p := range ps {
			if p.Description == "" {
				fmt.Fprintf(&b, "- [[%s]]\n", p.Name)
			} else {
				fmt.Fprintf(&b, "- [[%s]]: %s\n", p.Name, p.Description)
			}
		}
	}
	return os.WriteFile(filepath.Join(w.Root, "index.md"), []byte(b.String()), 0o644)
}

// Change is one page created, updated or deleted by a commit.
type Change struct {
	Action string // created, updated or deleted
	Name   string
}

// logEntry is one log.md entry in Karpathy's format: "## [2026-12-21] ingest | RFC 12".
func logEntry(t time.Time, op, title string, changes []Change) string {
	var b strings.Builder
	fmt.Fprintf(&b, "\n## [%s] %s | %s\n", t.Format("2006-01-02"), op, title)
	if len(changes) > 0 {
		b.WriteString("\n")
	}
	for _, c := range changes {
		fmt.Fprintf(&b, "- %s [[%s]]\n", c.Action, c.Name)
	}
	return b.String()
}
