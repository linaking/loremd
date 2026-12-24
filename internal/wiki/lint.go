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
	key  string // for an uncited claim, its entry in uncited.txt
}

// Uncited reports whether the problem is a claim without a footnote.
func (p Problem) Uncited() bool { return p.key != "" }

func (p Problem) String() string { return fmt.Sprintf("%s:%d: %s", p.Path, p.Line, p.Msg) }

var (
	wikilinkRE   = regexp.MustCompile(`(!?)\[\[([^\]\n]*)\]\]`)
	footRefRE    = regexp.MustCompile(`\[\^([^\]\s]+)\]`)
	footDefRE    = regexp.MustCompile(`^ {0,3}\[\^([^\]\s]+)\]:\s*(.*)$`)
	headingRE    = regexp.MustCompile(`^ {0,3}(#{1,6})(?:\s+(.*?))?\s*#*\s*$`)
	listItemRE   = regexp.MustCompile(`^\s*(?:[-*+]|\d+[.)])\s+(.*)$`)
	todoRE       = regexp.MustCompile(`^\[[ xX]\](\s|$)`)
	tableDelimRE = regexp.MustCompile(`^\|?\s*:?-+:?\s*(\|\s*:?-+:?\s*)*\|?$`)
	codeSpanRE   = regexp.MustCompile("`+[^`]*`+")
	imageRE      = regexp.MustCompile(`!\[[^\]]*\]\([^)]*\)`)
	// A Markdown link or image: 1 is "!", 2 the text, 3 the destination, 4 a quoted title.
	mdLinkRE  = regexp.MustCompile(`(!?)\[((?:[^\[\]\n]|\[[^\[\]\n]*\])*)\]\((<[^<>\n]*>|(?:[^()\n]|\([^()\n]*\))*?)(\s+"[^"\n]*")?\)`)
	qualifier = `(?:\s+\((?:inferred|ambiguous|uncertain)\))?$`
	// Source: [RFC 12](<sum-RFC 12.md>), optionally with the raw file and line: , raw/sum-rfc-12/rfc-12.md:90
	// The word comes first: "[^1]: [a](b)" without a space reads as a link reference definition.
	sourceCiteRE = regexp.MustCompile(`^Source: \[[^\[\]]*\]\((<[^<>]+>|[^\s<>]+)\)(?:,\s*(raw/.+):([1-9][0-9]*))?` + qualifier)
	// Stated by Ada Lovelace <ada@example.com>, 2026-12-18
	statedCiteRE = regexp.MustCompile(`^Stated by [^<>]*\S <[^<>\s@]+@[^<>\s@]+>, ([0-9]{4}-[0-9]{2}-[0-9]{2})` + qualifier)
)

// block is a paragraph, list item or table row: a claim when it says anything.
type block struct {
	line     int
	text     string
	todo     bool // a checkbox, which is a todo and not a claim
	proposed bool // inside a ## Proposed section
	item     bool // a list item
	indent   int  // a list item's indent
	cover    int  // the block whose citation also covers this one, or -1
}

type footDef struct {
	line int
	text string
}

type link struct {
	line   int
	target string // the page name, as written
	msg    string // what's wrong with how it's written, or ""
}

// parsed is a page's body as lint reads it.
type parsed struct {
	blocks []block
	defs   map[string]footDef
	links  []link
	// crowded are the lines of footnote definitions with no blank line above.
	crowded []int
}

// linkTarget is the page a link destination names, or "" for a link to
// anything else: a URL, a heading of the same page, or a file outside pages/.
func linkTarget(dest string) string {
	d, _, _ := strings.Cut(strings.Trim(dest, "<>"), "#")
	if d == "" || strings.Contains(d, ":") { // no page name holds a colon
		return ""
	}
	d = path.Clean(d)
	if ext := path.Ext(d); strings.HasPrefix(d, "../") || ext != "" && ext != ".md" {
		return ""
	}
	return strings.TrimSuffix(d, ".md")
}

// pageLinks are the links to pages in a line, code spans left out.
func pageLinks(line string) []link {
	var links []link
	for _, m := range mdLinkRE.FindAllStringSubmatch(codeSpanRE.ReplaceAllString(line, ""), -1) {
		l := link{target: linkTarget(m[3])}
		if m[1] == "!" || l.target == "" {
			continue
		}
		switch file, _, _ := strings.Cut(strings.Trim(m[3], "<>"), "#"); {
		case !strings.HasSuffix(file, ".md"):
			l.msg = fmt.Sprintf("link to %q needs the file name, ending in .md", file)
		case strings.Contains(m[3], " ") && !strings.HasPrefix(m[3], "<"):
			l.msg = fmt.Sprintf("link to %q has spaces, so write it as (<%s>)", file, file)
		}
		links = append(links, l)
	}
	return links
}

// parse reads a page's lines from bodyStart (0-based) on. It knows fenced code,
// headings, paragraphs, list items, tables, footnotes and links.
// shortcut: no indented code blocks, HTML blocks or setext headings; add them if wikis use them.
func parse(lines []string, bodyStart int) parsed {
	p := parsed{defs: map[string]footDef{}}
	var cur *block
	var def string // the footnote whose indented continuation lines follow
	var fence string
	var inTable, proposed bool
	// What a citation covers (ADR 0005): a paragraph covers the list or table
	// directly below it, with at most one blank line between, and a list item
	// covers the items nested under it.
	last, blanks := -1, 0 // the block just flushed, and blank lines since
	var open []int        // the list items enclosing the next one, outermost first
	inList, listCover, tableCover := false, -1, -1
	flush := func() {
		if cur != nil {
			p.blocks = append(p.blocks, *cur)
			cur = nil
			last, blanks = len(p.blocks)-1, 0
		}
	}
	// paraAbove is the paragraph directly above, or -1.
	paraAbove := func() int {
		if last >= 0 && blanks <= 1 && !p.blocks[last].item { // table rows never become last
			return last
		}
		return -1
	}
	// cut ends what a following list or table could attach to.
	cut := func() { last, inList, open = -1, false, nil }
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
			cut()
			fence, def, inTable = trimmed[:3], "", false
			continue
		}
		for _, l := range pageLinks(line) {
			l.line = n
			p.links = append(p.links, l)
		}
		for _, m := range wikilinkRE.FindAllString(codeSpanRE.ReplaceAllString(line, ""), -1) {
			p.links = append(p.links, link{line: n, msg: m + " is a wikilink: write a Markdown link, like [Title](file.md)"})
		}
		switch {
		case trimmed == "":
			flush()
			blanks++
			def, inTable = "", false
		case def != "" && (line[0] == ' ' || line[0] == '\t'):
			d := p.defs[def]
			d.text += " " + trimmed
			p.defs[def] = d
		case headingRE.MatchString(line):
			flush()
			cut()
			m := headingRE.FindStringSubmatch(line)
			if len(m[1]) <= 2 {
				proposed = len(m[1]) == 2 && strings.EqualFold(m[2], "Proposed")
			}
			def, inTable = "", false
		case footDefRE.MatchString(line):
			if def != "" {
				p.crowded = append(p.crowded, n)
			}
			flush()
			cut()
			m := footDefRE.FindStringSubmatch(line)
			if _, dup := p.defs[m[1]]; !dup {
				p.defs[m[1]] = footDef{n, strings.TrimSpace(m[2])}
			}
			def, inTable = m[1], false
		case strings.HasPrefix(trimmed, "|") && tableDelimRE.MatchString(trimmed):
			cur, inTable, def = nil, true, "" // the row above was the header, not a claim
			cut()
		case inTable:
			p.blocks = append(p.blocks, block{line: n, text: trimmed, proposed: proposed, cover: tableCover})
		case listItemRE.MatchString(line):
			flush()
			text := listItemRE.FindStringSubmatch(line)[1]
			indent := len(line) - len(strings.TrimLeft(line, " \t"))
			for len(open) > 0 && p.blocks[open[len(open)-1]].indent >= indent {
				open = open[:len(open)-1]
			}
			if !inList {
				inList, listCover = true, paraAbove()
			}
			cover := listCover
			if len(open) > 0 {
				cover = open[len(open)-1]
			}
			cur = &block{line: n, text: text, todo: todoRE.MatchString(text), proposed: proposed, item: true, indent: indent, cover: cover}
			open = append(open, len(p.blocks)) // where the next flush appends cur
			def = ""
		case strings.HasPrefix(trimmed, "|"):
			flush() // maybe a table header; the delimiter row on the next line drops it
			tableCover = paraAbove()
			cur = &block{line: n, text: trimmed, proposed: proposed, cover: -1}
			def = ""
		default:
			if cur == nil {
				cur = &block{line: n, proposed: proposed, cover: -1}
				inList, open = false, nil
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
	text = imageRE.ReplaceAllString(wikilinkRE.ReplaceAllString(text, ""), "")
	text = mdLinkRE.ReplaceAllStringFunc(text, func(l string) string {
		if linkTarget(mdLinkRE.FindStringSubmatch(l)[3]) != "" {
			return ""
		}
		return l
	})
	text = footRefRE.ReplaceAllString(text, "")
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
// decisions 8 to 10, ADR 0005). Problems are sorted by file, then line. An
// uncited claim recorded in uncited.txt isn't a problem: it comes back in known.
func (w *Wiki) Lint() (problems, known []Problem, err error) {
	pages, err := w.pages()
	if err != nil {
		return nil, nil, err
	}
	left, err := w.readUncited() // entries not yet matched to a claim
	if err != nil {
		return nil, nil, err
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
		return nil, nil, err
	}
	sources, raw := map[string]*Source{}, map[string][]rawFile{} // by summary page path
	for _, s := range srcs {
		sources[s.Path] = s
		if raw[s.Path], err = w.rawFiles(s); err != nil {
			return nil, nil, err
		}
	}

	linked := map[string]bool{} // lowercased names that another page links to
	for _, pg := range pages {
		rel, err := filepath.Rel(w.Root, pg.path)
		if err != nil {
			return nil, nil, err
		}
		rel = filepath.ToSlash(rel)
		report := func(line int, format string, args ...any) {
			problems = append(problems, Problem{Path: rel, Line: line, Msg: fmt.Sprintf(format, args...)})
		}
		lines, bodyStart, err := readBody(pg.path)
		if err != nil {
			return nil, nil, err
		}

		for _, other := range byName[strings.ToLower(pg.Name)] {
			if other.path != pg.path {
				otherRel, _ := filepath.Rel(w.Root, other.path)
				report(1, "page name %q clashes, ignoring case, with %s", pg.Name, filepath.ToSlash(otherRel))
			}
		}

		if a := w.Config.abbreviation(pg.PageKind); a != "" {
			if title, ok := strings.CutPrefix(pg.Name, a+"-"); !ok || title == "" {
				report(1, "page name %q must be %q and then a title, since its page kind is %s", pg.Name, a+"-", pg.PageKind)
			}
		}

		if path.Dir(rel) != PagesDir {
			report(1, "a page must be a file directly in %s/", PagesDir)
		}

		if pg.Parent != nil {
			line := 1 + slices.IndexFunc(lines[:bodyStart], func(l string) bool { return strings.HasPrefix(l, "parent:") })
			s, _ := pg.Parent.(string)
			s = strings.TrimSpace(s)
			switch {
			case s == "" || strings.Contains(s, "["):
				report(line, "parent must be the parent page's name, like parent: ent-Payments")
			case find(s) == nil:
				report(line, "missing parent %s: no page has that name", s)
			default:
				linked[strings.ToLower(pg.Name)] = true // a child sits in the hierarchy
				linked[strings.ToLower(s)] = true
			}
		}

		doc := parse(lines, bodyStart)
		for _, l := range doc.links {
			if l.msg != "" {
				report(l.line, "%s", l.msg)
			} else if find(l.target) == nil {
				report(l.line, "broken link to %s: no page has that name", l.target)
			} else if !strings.EqualFold(l.target, pg.Name) {
				linked[strings.ToLower(l.target)] = true
			}
		}

		for _, line := range doc.crowded {
			report(line, "footnote definitions need a blank line between them")
		}

		// cites is the summary page a footnote cites, or nil for a stated claim or a bad footnote.
		cites := map[string]*page{}
		for id, d := range doc.defs {
			if m := sourceCiteRE.FindStringSubmatch(d.text); m != nil {
				target := find(linkTarget(m[1]))
				if target != nil && target.PageKind != SummaryPageKind {
					report(d.line, "footnote [^%s] cites %s, which isn't a summary page", id, linkTarget(m[1]))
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
			report(d.line, `footnote [^%s] isn't a citation: want "Source: [Title](sum-Title.md)" with an optional ", raw/<file>:<line>", or "Stated by Name <email>, YYYY-MM-DD", then an optional (inferred), (ambiguous) or (uncertain)`, id)
		}

		covered := make([]bool, len(doc.blocks))
		for i, bl := range doc.blocks {
			refs := footRefRE.FindAllStringSubmatch(codeSpanRE.ReplaceAllString(bl.text, ""), -1)
			covered[i] = len(refs) > 0 || bl.cover >= 0 && covered[bl.cover]
			if bl.todo || !says(bl.text) {
				continue
			}
			// A summary page's own source covers the whole page.
			if !covered[i] && pg.PageKind != SummaryPageKind {
				p := Problem{Path: rel, Line: bl.line, Msg: "claim has no footnote", key: uncitedKey(pg.Name, bl.text)}
				if left[p.key] > 0 {
					left[p.key]--
					p.Msg = "known uncited claim"
					known = append(known, p)
				} else {
					problems = append(problems, p)
				}
			}
			for _, r := range refs {
				if _, ok := doc.defs[r[1]]; !ok {
					report(bl.line, "footnote [^%s] has no definition", r[1])
				} else if src := cites[r[1]]; src != nil && src.Proposed && !bl.proposed && src.path != pg.path { // a proposed source's own summary page may describe it
					report(bl.line, "claim cites proposed source %s outside the page's ## Proposed section", src.Name)
				}
			}
		}
	}

	for _, pg := range pages {
		if pg.PageKind != SummaryPageKind && !linked[strings.ToLower(pg.Name)] {
			rel, _ := filepath.Rel(w.Root, pg.path)
			problems = append(problems, Problem{Path: filepath.ToSlash(rel), Line: 1, Msg: fmt.Sprintf("orphan page: no other page links to %s and it has no parent", pg.Name)})
		}
	}

	for _, ps := range [][]Problem{problems, known} {
		slices.SortFunc(ps, func(a, b Problem) int {
			if c := strings.Compare(a.Path, b.Path); c != 0 {
				return c
			}
			if a.Line != b.Line {
				return a.Line - b.Line
			}
			return strings.Compare(a.Msg, b.Msg)
		})
	}
	return problems, known, nil
}

// LinksTo finds where other pages link to the page named name, ignoring case:
// links in the body, footnotes included, and parent fields.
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
			found = append(found, Problem{Path: filepath.ToSlash(rel), Line: line, Msg: "links to " + name})
		}
		if s, ok := pg.Parent.(string); ok {
			if strings.EqualFold(strings.TrimSpace(s), name) {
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
