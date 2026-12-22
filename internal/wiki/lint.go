package wiki

import (
	"fmt"
	"math"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// Problem is one thing lint found, at a wiki-relative file and 1-based line.
type Problem struct {
	Path string
	Line int
	Msg  string
}

func (p Problem) String() string { return fmt.Sprintf("%s:%d: %s", p.Path, p.Line, p.Msg) }

var (
	wikilinkRE   = regexp.MustCompile(`(!?)\[\[([^\]\n]*)\]\]`)
	footRefRE    = regexp.MustCompile(`\[\^([^\]\s]+)\]`)
	footDefRE    = regexp.MustCompile(`^ {0,3}\[\^([^\]\s]+)\]:\s*(.*)$`)
	headingRE    = regexp.MustCompile(`^ {0,3}(#{1,6})(?:\s+(.*?))?\s*#*\s*$`)
	listItemRE   = regexp.MustCompile(`^\s*(?:[-*+]|\d+[.)])\s+(.*)$`)
	todoRE       = regexp.MustCompile(`^\[[ xX]\]`)
	tableDelimRE = regexp.MustCompile(`^\|?\s*:?-+:?\s*(\|\s*:?-+:?\s*)*\|?$`)
	codeSpanRE   = regexp.MustCompile("`+[^`]*`+")
	imageRE      = regexp.MustCompile(`!\[[^\]]*\]\([^)]*\)`)
	parentRE     = regexp.MustCompile(`^\[\[([^\]]+)\]\]$`)
	qualifier    = `(?:\s+\((?:inferred|ambiguous|uncertain)\))?$`
	// [[RFC 12]], optionally with the raw file and line: [[RFC 12]], raw/rfc-12/rfc-12.md:90
	sourceCiteRE = regexp.MustCompile(`^\[\[([^\]]+)\]\](?:,\s*(raw/.+):([1-9][0-9]*))?` + qualifier)
	// Stated by Ada Lovelace <ada@example.com>, 2026-12-18
	statedCiteRE = regexp.MustCompile(`^Stated by [^<>]*\S <[^<>\s@]+@[^<>\s@]+>, ([0-9]{4}-[0-9]{2}-[0-9]{2})` + qualifier)
)

// block is a paragraph, list item or table row: a claim when it says anything.
type block struct {
	line     int
	text     string
	todo     bool // a checkbox, which is a todo and not a claim
	proposed bool // inside a ## Proposed section
}

type footDef struct {
	line int
	text string
}

type link struct {
	line   int
	target string // the page name, as written
}

// parsed is a page's body as lint reads it.
type parsed struct {
	blocks []block
	defs   map[string]footDef
	links  []link
}

// linkTarget is the page a wikilink names: folders, headings, block refs,
// aliases and a .md suffix are dropped. It's "" for a link within the page.
func linkTarget(s string) string {
	s, _, _ = strings.Cut(s, "|")
	s, _, _ = strings.Cut(s, "#")
	s = strings.TrimSpace(strings.TrimSuffix(s, `\`)) // [[A\|b]] escapes the pipe inside a table
	s = path.Base(strings.ReplaceAll(s, `\`, "/"))
	if s == "." || s == "/" {
		return ""
	}
	return strings.TrimSuffix(s, ".md")
}

// parse reads a page's lines from bodyStart (0-based) on. It knows fenced code,
// headings, paragraphs, list items, tables, footnotes and wikilinks.
// shortcut: no indented code blocks, HTML blocks or setext headings; add them if wikis use them.
func parse(lines []string, bodyStart int) parsed {
	p := parsed{defs: map[string]footDef{}}
	var cur *block
	var def string // the footnote whose indented continuation lines follow
	var fence string
	var inTable, proposed bool
	flush := func() {
		if cur != nil {
			p.blocks = append(p.blocks, *cur)
			cur = nil
		}
	}
	for i := bodyStart; i < len(lines); i++ {
		line, n := lines[i], i+1
		trimmed := strings.TrimSpace(line)
		if fence != "" {
			if strings.HasPrefix(trimmed, fence) {
				fence = ""
			}
			continue
		}
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			flush()
			fence, def, inTable = trimmed[:3], "", false
			continue
		}
		for _, m := range wikilinkRE.FindAllStringSubmatch(codeSpanRE.ReplaceAllString(line, ""), -1) {
			// An embed of a non-page file, like ![[diagram.png]], isn't a link to a page.
			if ext := path.Ext(linkTarget(m[2])); m[1] == "!" && ext != "" && ext != ".md" {
				continue
			}
			if t := linkTarget(m[2]); t != "" {
				p.links = append(p.links, link{n, t})
			}
		}
		switch {
		case trimmed == "":
			flush()
			def, inTable = "", false
		case def != "" && (line[0] == ' ' || line[0] == '\t'):
			d := p.defs[def]
			d.text += " " + trimmed
			p.defs[def] = d
		case headingRE.MatchString(line):
			flush()
			m := headingRE.FindStringSubmatch(line)
			if len(m[1]) <= 2 {
				proposed = len(m[1]) == 2 && strings.EqualFold(m[2], "Proposed")
			}
			def, inTable = "", false
		case footDefRE.MatchString(line):
			flush()
			m := footDefRE.FindStringSubmatch(line)
			if _, dup := p.defs[m[1]]; !dup {
				p.defs[m[1]] = footDef{n, strings.TrimSpace(m[2])}
			}
			def, inTable = m[1], false
		case strings.HasPrefix(trimmed, "|") && tableDelimRE.MatchString(trimmed):
			cur, inTable, def = nil, true, "" // the row above was the header, not a claim
		case inTable:
			p.blocks = append(p.blocks, block{line: n, text: trimmed, proposed: proposed})
		case listItemRE.MatchString(line):
			flush()
			text := listItemRE.FindStringSubmatch(line)[1]
			cur = &block{line: n, text: text, todo: todoRE.MatchString(text), proposed: proposed}
			def = ""
		case strings.HasPrefix(trimmed, "|"):
			flush() // maybe a table header; the delimiter row on the next line drops it
			cur = &block{line: n, text: trimmed, proposed: proposed}
			def = ""
		default:
			if cur == nil {
				cur = &block{line: n, proposed: proposed}
			}
			cur.text += " " + trimmed
			def = ""
		}
	}
	flush()
	return p
}

// says reports whether a block says anything beyond links and footnote marks,
// so a list of links, a rule or a lone image isn't taken for a claim.
func says(text string) bool {
	text = footRefRE.ReplaceAllString(wikilinkRE.ReplaceAllString(text, ""), "")
	text = imageRE.ReplaceAllString(text, "")
	return strings.IndexFunc(text, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) >= 0
}

// readBody reads a page's lines and the 0-based line its body starts on, after
// any frontmatter. pages() has already rejected an unclosed frontmatter.
func readBody(path string) ([]string, int, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, 0, err
	}
	lines := strings.Split(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n")
	if lines[0] != "---" {
		return lines, 0, nil
	}
	return lines, slices.Index(lines[1:], "---") + 2, nil
}

// Lint runs every check that needs no LLM on the whole wiki (architecture
// decisions 8 to 10, ADR 0005). Problems are sorted by file, then line.
func (w *Wiki) Lint() ([]Problem, error) {
	pages, err := w.pages()
	if err != nil {
		return nil, err
	}
	byName := map[string][]page{}
	for _, pg := range pages {
		k := strings.ToLower(pg.Name)
		byName[k] = append(byName[k], pg)
	}
	find := func(name string) *page {
		if ps := byName[strings.ToLower(name)]; len(ps) > 0 {
			return &ps[0]
		}
		return nil
	}

	srcs, err := w.Sources()
	if err != nil {
		return nil, err
	}
	sources, raw := map[string]*Source{}, map[string][]rawFile{} // by summary page path
	for _, s := range srcs {
		sources[s.Path] = s
		if raw[s.Path], err = w.rawFiles(s); err != nil {
			return nil, err
		}
	}

	var problems []Problem
	linked := map[string]bool{} // lowercased names that another page links to
	for _, pg := range pages {
		rel, err := filepath.Rel(w.Root, pg.path)
		if err != nil {
			return nil, err
		}
		rel = filepath.ToSlash(rel)
		report := func(line int, format string, args ...any) {
			problems = append(problems, Problem{rel, line, fmt.Sprintf(format, args...)})
		}
		lines, bodyStart, err := readBody(pg.path)
		if err != nil {
			return nil, err
		}

		for _, other := range byName[strings.ToLower(pg.Name)] {
			if other.path != pg.path {
				otherRel, _ := filepath.Rel(w.Root, other.path)
				report(1, "page name %q clashes, ignoring case, with %s", pg.Name, filepath.ToSlash(otherRel))
			}
		}

		if pg.Parent != nil {
			line := 1 + slices.IndexFunc(lines[:bodyStart], func(l string) bool { return strings.HasPrefix(l, "parent:") })
			s, _ := pg.Parent.(string)
			m := parentRE.FindStringSubmatch(strings.TrimSpace(s))
			switch {
			case m == nil:
				report(line, `parent must be a quoted wikilink, like parent: "[[Payments]]"`)
			case find(linkTarget(m[1])) == nil:
				report(line, "missing parent [[%s]]: no page has that name", linkTarget(m[1]))
			default:
				linked[strings.ToLower(pg.Name)] = true // a child sits in the hierarchy
				linked[strings.ToLower(linkTarget(m[1]))] = true
			}
		}

		doc := parse(lines, bodyStart)
		for _, l := range doc.links {
			if find(l.target) == nil {
				report(l.line, "broken link [[%s]]: no page has that name", l.target)
			} else if !strings.EqualFold(l.target, pg.Name) {
				linked[strings.ToLower(l.target)] = true
			}
		}

		// cites is the summary page a footnote cites, or nil for a stated claim or a bad footnote.
		cites := map[string]*page{}
		for id, d := range doc.defs {
			if m := sourceCiteRE.FindStringSubmatch(d.text); m != nil {
				target := find(linkTarget(m[1]))
				if target != nil && target.PageKind != SummaryPageKind {
					report(d.line, "footnote [^%s] cites [[%s]], which isn't a summary page", id, linkTarget(m[1]))
				}
				if target != nil && target.PageKind == SummaryPageKind {
					cites[id] = target
					if m[2] != "" {
						line, err := strconv.Atoi(m[3])
						if err != nil {
							line = math.MaxInt // too long for an int, so past any file's end
						}
						if msg := rawCitation(sources[target.path], raw[target.path], m[2], line); msg != "" {
							report(d.line, "footnote [^%s]: %s", id, msg)
						}
					}
				}
				continue // a missing page is reported as a broken link
			}
			if m := statedCiteRE.FindStringSubmatch(d.text); m != nil {
				if _, err := time.Parse(dateFormat, m[1]); err != nil {
					report(d.line, "footnote [^%s]: %s isn't a date", id, m[1])
				}
				continue
			}
			report(d.line, `footnote [^%s] isn't a citation: want "[[Summary page]]" with an optional ", raw/<file>:<line>", or "Stated by Name <email>, YYYY-MM-DD", then an optional (inferred), (ambiguous) or (uncertain)`, id)
		}

		for _, bl := range doc.blocks {
			if bl.todo || !says(bl.text) {
				continue
			}
			refs := footRefRE.FindAllStringSubmatch(codeSpanRE.ReplaceAllString(bl.text, ""), -1)
			if len(refs) == 0 {
				report(bl.line, "claim has no footnote")
			}
			for _, r := range refs {
				if _, ok := doc.defs[r[1]]; !ok {
					report(bl.line, "footnote [^%s] has no definition", r[1])
				} else if src := cites[r[1]]; src != nil && src.Proposed && !bl.proposed && src.path != pg.path { // a proposed source's own summary page may describe it
					report(bl.line, "claim cites proposed source [[%s]] outside the page's ## Proposed section", src.Name)
				}
			}
		}
	}

	for _, pg := range pages {
		if pg.PageKind != SummaryPageKind && !linked[strings.ToLower(pg.Name)] {
			rel, _ := filepath.Rel(w.Root, pg.path)
			problems = append(problems, Problem{filepath.ToSlash(rel), 1, fmt.Sprintf("orphan page: no other page links to [[%s]] and it has no parent", pg.Name)})
		}
	}

	slices.SortFunc(problems, func(a, b Problem) int {
		if c := strings.Compare(a.Path, b.Path); c != 0 {
			return c
		}
		if a.Line != b.Line {
			return a.Line - b.Line
		}
		return strings.Compare(a.Msg, b.Msg)
	})
	return problems, nil
}

// LinksTo finds where other pages link to the page named name, ignoring case:
// wikilinks in the body, footnotes included, and parent fields.
func (w *Wiki) LinksTo(name string) ([]Problem, error) {
	pages, err := w.pages()
	if err != nil {
		return nil, err
	}
	var found []Problem
	for _, pg := range pages {
		if strings.EqualFold(pg.Name, name) {
			continue
		}
		rel, err := filepath.Rel(w.Root, pg.path)
		if err != nil {
			return nil, err
		}
		lines, bodyStart, err := readBody(pg.path)
		if err != nil {
			return nil, err
		}
		at := func(line int) {
			found = append(found, Problem{filepath.ToSlash(rel), line, fmt.Sprintf("links to [[%s]]", name)})
		}
		if s, ok := pg.Parent.(string); ok {
			if m := parentRE.FindStringSubmatch(strings.TrimSpace(s)); m != nil && strings.EqualFold(linkTarget(m[1]), name) {
				at(1 + slices.IndexFunc(lines[:bodyStart], func(l string) bool { return strings.HasPrefix(l, "parent:") }))
			}
		}
		for _, l := range parse(lines, bodyStart).links {
			if strings.EqualFold(l.target, name) {
				at(l.line)
			}
		}
	}
	slices.SortFunc(found, func(a, b Problem) int {
		if c := strings.Compare(a.Path, b.Path); c != 0 {
			return c
		}
		return a.Line - b.Line
	})
	return found, nil
}
