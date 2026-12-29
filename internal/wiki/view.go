package wiki

import (
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// What a front end reads to show a wiki's pages and the proof behind their claims.

// Page is one page as a reader lists it.
type Page struct {
	Name, Title, Kind, Parent, Description string
	Proposed                               bool
	Path                                   string // wiki-relative: pages/ent-Payments.md
}

// Pages lists every page, ordered by name ignoring case.
func (w *Wiki) Pages() ([]Page, error) {
	pages, err := w.pages()
	if err != nil {
		return nil, err
	}
	out := make([]Page, len(pages))
	for i, p := range pages {
		rel, err := filepath.Rel(w.Root, p.path)
		if err != nil {
			return nil, err
		}
		parent, _ := p.Parent.(string)
		out[i] = Page{p.Name, w.title(p.Name), p.PageKind, strings.TrimSpace(parent), p.Description, p.Proposed, filepath.ToSlash(rel)}
	}
	slices.SortFunc(out, func(a, b Page) int { return compareNames(a.Name, b.Name) })
	return out, nil
}

// Cite is one footnote behind a claim: a source, a person, or neither when it
// isn't in a citation's shape.
type Cite struct {
	Text   string  // the footnote as written
	Source *Source // the cited summary page's source
	Raw    string  // the cited raw file, "" when the citation names none
	Line   int
	Who    string // who stated the claim
	Date   string
}

// Claim is one claim of a page.
type Claim struct {
	Line     int  // 1-based, in the file
	Proposed bool // inside a ## Proposed section
	Cites    []Cite
}

// ReadPage returns a page's lines, the 0-based line its body starts on, and its
// claims with what each cites, as lint counts them (ADR 0005). srcs is Sources().
func (w *Wiki) ReadPage(p Page, srcs []*Source) (lines []string, bodyStart int, claims []Claim, err error) {
	b, err := w.readInside(p.Path)
	if err != nil {
		return nil, 0, nil, err
	}
	lines = strings.Split(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n")
	if lines[0] == "---" {
		bodyStart = slices.Index(lines[1:], "---") + 2
	}
	source := func(name string) *Source {
		if i := slices.IndexFunc(srcs, func(s *Source) bool { return strings.EqualFold(s.Name, name) }); i >= 0 {
			return srcs[i]
		}
		return nil
	}
	doc := parse(lines, bodyStart)
	cites := make([][]Cite, len(doc.blocks))
	for i, bl := range doc.blocks {
		for _, r := range footRefRE.FindAllStringSubmatch(codeSpanRE.ReplaceAllString(bl.text, ""), -1) {
			d, ok := doc.defs[r[1]]
			c := Cite{Text: d.text}
			if !ok {
				c.Text = fmt.Sprintf("[^%s] has no definition", r[1])
			}
			if m := sourceCiteRE.FindStringSubmatch(d.text); m != nil {
				c.Source = source(LinkTarget(m[1]))
				c.Raw = m[2]
				c.Line, _ = strconv.Atoi(m[3])
			} else if m := statedCiteRE.FindStringSubmatch(d.text); m != nil {
				c.Date = m[1]
				who := strings.TrimPrefix(d.text, "Stated by ")
				c.Who = who[:strings.LastIndex(who, ", "+m[1])]
			}
			cites[i] = append(cites[i], c)
		}
		if len(cites[i]) == 0 && bl.cover >= 0 {
			cites[i] = cites[bl.cover]
		}
		if bl.todo || !says(bl.text) {
			continue
		}
		c := Claim{Line: bl.line, Proposed: bl.proposed, Cites: cites[i]}
		// A summary page's own source covers the whole page.
		if own := source(p.Name); len(c.Cites) == 0 && p.Kind == SummaryPageKind && own != nil {
			c.Cites = []Cite{{Source: own}}
		}
		claims = append(claims, c)
	}
	return lines, bodyStart, claims, nil
}

// ReadFile reads a wiki-relative file, never one outside the wiki.
func (w *Wiki) ReadFile(rel string) ([]byte, error) { return w.readInside(rel) }

// readInside reads a wiki-relative file. A teammate's push can plant a symlink or
// name a path, so nothing outside the wiki is ever opened.
func (w *Wiki) readInside(rel string) ([]byte, error) {
	root, err := os.OpenRoot(w.Root)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	f, err := root.Open(filepath.FromSlash(rel))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(f)
}

// RawLines are the lines of a raw file that s's citation names.
func (w *Wiki) RawLines(s *Source, path string) ([]string, error) {
	if s.Raw == "" || !strings.HasPrefix(path, s.Raw+"/") {
		return nil, fmt.Errorf("%s isn't in the raw folder of %s", path, s.Name)
	}
	b, err := w.readInside(path)
	if err != nil {
		return nil, err
	}
	return strings.Split(strings.TrimSuffix(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n"), "\n"), nil
}

// PendingNames are the sources with a raw file that isn't ingested in its current form.
func (w *Wiki) PendingNames(srcs []*Source) (map[string]bool, error) {
	pending := map[string]bool{}
	for _, s := range srcs {
		if s.Index {
			continue
		}
		files, err := w.rawFiles(s)
		if err != nil {
			return nil, err
		}
		pending[s.Name] = slices.ContainsFunc(files, rawFile.pending)
	}
	return pending, nil
}

// failedPath marks, per machine, a source whose last pull failed.
func (w *Wiki) failedPath(name string) string {
	return filepath.Join(w.Root, ".loremd", "failed", name)
}

func (w *Wiki) markFailed(s *Source, failed bool) {
	path := w.failedPath(s.Name)
	var err error
	if failed {
		if err = os.MkdirAll(filepath.Dir(path), 0o755); err == nil {
			err = os.WriteFile(path, nil, 0o644)
		}
	} else if err = os.Remove(path); os.IsNotExist(err) {
		err = nil
	}
	if err != nil { // only a mark: the pull's own result matters more
		slog.Debug("marking a failed pull", "source", s.Name, "err", err)
	}
}

// PullFailed reports whether the source's last pull on this machine failed.
func (w *Wiki) PullFailed(s *Source) bool {
	_, err := os.Stat(w.failedPath(s.Name))
	return err == nil
}
