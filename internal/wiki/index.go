package wiki

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"go.yaml.in/yaml/v4"
)

// Files at the wiki root that are not pages.
var specialFiles = []string{"index.md", "log.md", "schema.md"}

type page struct {
	Name        string
	path        string
	PageKind    string `yaml:"kind"`
	Description string `yaml:"description"`
	Parent      any    `yaml:"parent"` // a string when written right: ent-Payments
	Proposed    bool   `yaml:"proposed"`
}

// isPagePath reports whether a wiki-relative, slash-separated path is a page.
func isPagePath(rel string) bool {
	if !strings.HasSuffix(rel, ".md") || slices.Contains(specialFiles, rel) {
		return false
	}
	dirs := strings.Split(rel, "/")
	dirs = dirs[:len(dirs)-1]
	return !(len(dirs) > 0 && dirs[0] == "raw") && !slices.ContainsFunc(dirs, func(d string) bool { return strings.HasPrefix(d, ".") })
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
		p := page{Name: pageName(rel), path: path}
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
	lines := strings.Split(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n")
	if lines[0] != "---" {
		return nil
	}
	end := slices.Index(lines[1:], "---")
	if end < 0 {
		return fmt.Errorf("frontmatter has no closing ---")
	}
	if err := yaml.Unmarshal([]byte(strings.Join(lines[1:1+end], "\n")), into); err != nil {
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
	byPageKind := map[string][]page{}
	for _, p := range pages {
		byPageKind[p.PageKind] = append(byPageKind[p.PageKind], p)
	}
	// Schema page kinds in schema order, then unknown ones by name, then pages with none.
	var order []string
	for _, k := range w.Config.PageKinds {
		order = append(order, k.Name)
	}
	var unknown []string
	for k := range byPageKind {
		if k != "" && !slices.Contains(order, k) {
			unknown = append(unknown, k)
		}
	}
	slices.Sort(unknown)
	order = append(append(order, unknown...), "")

	var b strings.Builder
	b.WriteString("# Index\n")
	for _, kind := range order {
		ps := byPageKind[kind]
		if len(ps) == 0 {
			continue
		}
		slices.SortFunc(ps, func(a, b page) int { return compareNames(a.Name, b.Name) })
		heading := kind
		if heading == "" {
			heading = "(no page kind)"
		}
		fmt.Fprintf(&b, "\n## %s\n\n", heading)
		for _, p := range ps {
			if p.Description == "" {
				fmt.Fprintf(&b, "- %s\n", w.rootLink(p.Name))
			} else {
				fmt.Fprintf(&b, "- %s: %s\n", w.rootLink(p.Name), fromRoot(p.Description))
			}
		}
	}
	return os.WriteFile(filepath.Join(w.Root, "index.md"), []byte(b.String()), 0o644)
}

// fromRoot points a page's links to other pages at them from the wiki's root.
func fromRoot(s string) string {
	return replaceOutsideCode(s, mdLinkRE, func(link string) string {
		m := mdLinkRE.FindStringSubmatch(link)
		if m[1] == "!" || linkTarget(m[3]) == "" {
			return link
		}
		return "[" + m[2] + "](" + destination(PagesDir+"/"+strings.Trim(m[3], "<>")) + m[4] + ")"
	})
}

// Change is one page created, updated or deleted by a commit.
type Change struct {
	Action string // created, updated or deleted
	Name   string
}

// compareNames orders page names ignoring case, then exactly, so the order is total.
func compareNames(a, b string) int {
	if c := strings.Compare(strings.ToLower(a), strings.ToLower(b)); c != 0 {
		return c
	}
	return strings.Compare(a, b)
}

// commitMessage is a git commit's subject: a log.md heading without its date.
func commitMessage(op, title string) string { return op + " | " + title }

// logEntry is one log.md entry in Karpathy's format: "## [2026-12-21] ingest | sum-RFC 12".
func (w *Wiki) logEntry(t time.Time, op, title string, changes []Change) string {
	var b strings.Builder
	fmt.Fprintf(&b, "\n## [%s] %s\n", t.Format("2006-01-02"), commitMessage(op, title))
	if len(changes) > 0 {
		b.WriteString("\n")
	}
	for _, c := range changes {
		fmt.Fprintf(&b, "- %s %s\n", c.Action, w.rootLink(c.Name))
	}
	return b.String()
}
