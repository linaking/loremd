package tui

import (
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"charm.land/glamour/v2"
	gansi "charm.land/glamour/v2/ansi"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/linaking/loremd/v2/internal/markdown"
	"github.com/linaking/loremd/v2/internal/wiki"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/text"
)

// Glamour says nothing about where a claim, link or heading lands, so each is
// marked in the Markdown with zero-width tag characters that survive wrapping:
// U+E0001, a tag letter for what it is, and two tag characters for its number.
const (
	markStart = '\U000E0001'
	markBase  = 0xE0020
	markRadix = 95
)

func mark(kind rune, n int) string {
	return string([]rune{markStart, 0xE0000 + kind, rune(markBase + n/markRadix), rune(markBase + n%markRadix)})
}

var (
	markRE = regexp.MustCompile(`\x{E0001}([\x{E0061}-\x{E007A}])([\x{E0020}-\x{E007E}])([\x{E0020}-\x{E007E}])`)
	// What comes before a claim's words on its first line.
	prefixRE  = regexp.MustCompile(`^\s*(?:>\s*)*(?:(?:[-*+]|\d+[.)]|#{1,6})\s+)?(?:\[[ xX]\]\s+)?`)
	headingRE = regexp.MustCompile(`^ {0,3}#{1,6}\s+(.*?)[\s#]*$`)
	urlRE     = regexp.MustCompile(`<[^<>]*>|(?:https?://|www\.)\S+`)
	imageRE   = regexp.MustCompile(`!\[`)
	mathRE    = regexp.MustCompile(`\$([^\s$](?:[^$\n]*[^\s$])?)\$`)
	linkOpen  = regexp.MustCompile("\x1b]8;[^;\x07\x1b]*;([^\x07\x1b]*)(?:\x07|\x1b\\\\)")
)

// clean makes a string from the wiki safe to put on screen: no control
// characters, so no escape sequences, and none of the marks.
func clean(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\t':
			return ' '
		case r == '\n':
			return r
		case unicode.IsControl(r) || r >= 0xE0000 && r <= 0xE007F:
			return -1
		}
		return r
	}, strings.ReplaceAll(s, "\t", "    "))
}

// oneLine is clean on a single line.
func oneLine(s string) string { return strings.Join(strings.Fields(clean(s)), " ") }

type pageLink struct {
	dest string
	line int // in rendered.lines
}

type heading struct {
	text string
	line int
}

// rendered is a page laid out for one width.
type rendered struct {
	lines    []string // still marked
	claims   []int    // each claim's line, -1 if it didn't show
	links    []pageLink
	headings []heading
}

// splice replaces s[at:to] with text.
type splice struct {
	at, to int
	text   string
}

// apply makes the splices, which must ascend and not overlap.
func apply(s string, splices []splice) string {
	var b strings.Builder
	end := 0
	for _, i := range splices {
		b.WriteString(s[end:i.at])
		b.WriteString(i.text)
		end = i.to
	}
	b.WriteString(s[end:])
	return b.String()
}

// markWord marks a line's first word. A mark next to or inside a bare URL would
// stop it being a link, so URLs are passed over.
func markWord(l, m string) string {
	from := len(prefixRE.FindString(l))
	words := urlRE.ReplaceAllStringFunc(l[from:], func(u string) string { return strings.Repeat(" ", len(u)) })
	if j := strings.IndexFunc(words, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }); j >= 0 {
		_, size := utf8.DecodeRuneInString(words[j:])
		return l[:from+j+size] + m + l[from+j+size:]
	}
	return l + " " + m
}

func inRanges(code []text.Segment, i int) bool {
	for _, c := range code {
		if i >= c.Start && i < c.Stop {
			return true
		}
	}
	return false
}

// prepare marks the body's claims and headings, and rewrites what Glamour can't
// show as the app wants it: images become their alt text as a link, and math
// stays as source.
func prepare(lines []string, bodyStart int, claims []wiki.Claim) (md string, headings []string) {
	body := make([]string, len(lines)-bodyStart)
	for i, l := range lines[bodyStart:] {
		body[i] = clean(l)
	}
	at := map[int]int{}
	for i, c := range claims {
		at[c.Line-1-bodyStart] = i
	}
	code := markdown.CodeRanges([]byte(strings.Join(body, "\n")))
	offset, inMath := 0, false
	for i, l := range body {
		start := offset
		offset += len(l) + 1
		first := start + len(l) - len(strings.TrimLeft(l, " \t"))
		if inRanges(code, first) && strings.TrimSpace(l) != "" {
			continue
		}
		if m := headingRE.FindStringSubmatch(l); m != nil {
			body[i] = markWord(l, mark('h', len(headings)))
			headings = append(headings, m[1])
		} else if n, ok := at[i]; ok {
			body[i] = markWord(l, mark('c', n))
		}
		if strings.TrimSpace(l) == "$$" {
			if inMath = !inMath; inMath {
				body[i] = "```\n" + body[i]
			} else {
				body[i] += "\n```"
			}
		}
	}
	md = strings.Join(body, "\n")

	code = markdown.CodeRanges([]byte(md))
	var b strings.Builder
	end := 0
	for _, m := range mathRE.FindAllStringSubmatchIndex(md, -1) {
		if inRanges(code, m[0]) || !strings.ContainsAny(md[m[2]:m[3]], `\_^{`) {
			continue
		}
		b.WriteString(md[end:m[0]] + "`" + md[m[0]:m[1]] + "`")
		end = m[1]
	}
	md = b.String() + md[end:]

	// Without its "!", an image is a link that shows its alt text.
	code = markdown.CodeRanges([]byte(md))
	var images []splice
	for _, m := range imageRE.FindAllStringIndex(md, -1) {
		if !inRanges(code, m[0]) {
			images = append(images, splice{m[0], m[1], "[image: "})
		}
	}
	return apply(md, images), headings
}

// markLinks marks each link's text and returns their destinations in order.
func markLinks(md string) (string, []string) {
	src := []byte(md)
	doc := goldmark.New(goldmark.WithExtensions(extension.GFM, extension.DefinitionList)).Parser().Parse(text.NewReader(src))
	var dests []string
	var ins []splice
	last := 0
	ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch l := n.(type) {
		case *ast.Link:
			for c := l.FirstChild(); c != nil; c = c.FirstChild() {
				if t, ok := c.(*ast.Text); ok {
					if t.Segment.Start >= last {
						ins = append(ins, splice{t.Segment.Start, t.Segment.Start, mark('l', len(dests))})
						last = t.Segment.Start
						dests = append(dests, string(l.Destination))
					}
					break
				}
			}
		case *ast.AutoLink:
			if l.AutoLinkType == ast.AutoLinkEmail {
				break // an address, such as a stated claim's, not somewhere to go
			}
			// A bare URL can't be marked inside, so it becomes [url](url).
			label := string(l.Label(src))
			if j := strings.Index(md[last:], label); j >= 0 {
				from, to := last+j, last+j+len(label)
				if from > 0 && md[from-1] == '<' && to < len(md) && md[to] == '>' {
					from, to = from-1, to+1
				}
				url := string(l.URL(src))
				ins = append(ins, splice{from, to, "[" + mark('l', len(dests)) + label + "](<" + url + ">)"})
				last = to
				dests = append(dests, string(l.URL(src)))
			}
		}
		return ast.WalkContinue, nil
	})
	return apply(md, ins), dests
}

var (
	destRE       = regexp.MustCompile(`\]\((?:<[^<>]*>|[^()\s]*)\)`) // a link's destination, which doesn't show
	tableDelimRE = regexp.MustCompile(`^\s*\|?\s*:?-+:?\s*(\|\s*:?-+:?\s*)*\|?\s*$`)
	cellSplitRE  = regexp.MustCompile(`(?:^|[^\\])\|`)
)

// chunk is a run of Markdown and the width to render it at.
type chunk struct {
	md    string
	width int
}

// chunks sets apart each table too wide for width, so it keeps its own width and
// scrolls sideways while the rest wraps.
// shortcut: a table in a blockquote is squeezed to the pane. Parse with goldmark if
// wikis quote wide tables.
func chunks(md string, width int) []chunk {
	lines := strings.Split(md, "\n")
	code := markdown.CodeRanges([]byte(md))
	var out []chunk
	start, offset := 0, 0
	for i := 0; i < len(lines); i++ {
		indent := len(lines[i]) - len(strings.TrimLeft(lines[i], " \t"))
		if !strings.Contains(lines[i], "|") || inRanges(code, offset+indent) || i+1 >= len(lines) ||
			!strings.Contains(lines[i+1], "|") || !tableDelimRE.MatchString(lines[i+1]) {
			offset += len(lines[i]) + 1
			continue
		}
		end := i
		var cols []int
		for ; end < len(lines) && strings.Contains(lines[end], "|"); end++ {
			offset += len(lines[end]) + 1
			if end == i+1 {
				continue
			}
			row := strings.TrimPrefix(strings.TrimSuffix(strings.TrimSpace(lines[end]), "|"), "|")
			for c, cell := range cellSplitRE.Split(row, -1) {
				if c == len(cols) {
					cols = append(cols, 0)
				}
				cols[c] = max(cols[c], lipgloss.Width(destRE.ReplaceAllString(strings.TrimSpace(cell), "]"))+1)
			}
		}
		natural := 0
		for _, c := range cols {
			natural += c + 3
		}
		if natural > width {
			table := slices.Clone(lines[i:end])
			for k := range table { // on its own, an indented table would read as code
				table[k] = strings.TrimSpace(table[k])
			}
			out = append(out, chunk{strings.Join(lines[start:i], "\n"), width}, chunk{strings.Join(table, "\n"), natural})
			start = end
		}
		i = end - 1
	}
	return append(out, chunk{strings.Join(lines[start:], "\n"), width})
}

// render lays out a page's body, width columns wide.
func render(lines []string, bodyStart int, claims []wiki.Claim, width int) (rendered, error) {
	md, headings := prepare(lines, bodyStart, claims)
	md, dests := markLinks(markdown.ListCitations(md))
	r := rendered{claims: make([]int, len(claims))}
	for i := range r.claims {
		r.claims[i] = -1
	}
	for _, c := range chunks(md, width) {
		if strings.TrimSpace(c.md) == "" {
			continue
		}
		out, err := markdown.Glamour(c.md, c.width, glamour.WithHyperlinkMode(gansi.HyperlinkModeInline), glamour.WithInlineTableLinks(true))
		if err != nil {
			return r, err
		}
		if len(r.lines) > 0 {
			r.lines = append(r.lines, "")
		}
		r.lines = append(r.lines, strings.Split(strings.Trim(out, "\n"), "\n")...)
	}
	for n, l := range r.lines {
		for _, m := range markRE.FindAllStringSubmatch(l, -1) {
			i := int([]rune(m[2])[0]-markBase)*markRadix + int([]rune(m[3])[0]-markBase)
			switch []rune(m[1])[0] - 0xE0000 {
			case 'c':
				if i < len(r.claims) && r.claims[i] < 0 {
					r.claims[i] = n
				}
			case 'l':
				if i < len(dests) {
					r.links = append(r.links, pageLink{dests[i], n})
				}
			case 'h':
				if i < len(headings) {
					r.headings = append(r.headings, heading{oneLine(headings[i]), n})
				}
			}
		}
	}
	return r, nil
}

// show is the lines for the screen, with link number selected in reverse video.
// Only web links stay clickable: any other destination means nothing to a terminal.
func (r rendered) show(selected int) []string {
	out := make([]string, len(r.lines))
	n := 0
	for i, l := range r.lines {
		for _, m := range markRE.FindAllStringIndex(l, -1) {
			if []rune(l[m[0]:m[1]])[1] != 0xE0000+'l' {
				continue
			}
			if n == selected {
				end := len(l)
				if j := strings.Index(l[m[1]:], "\x1b]8;;"); j >= 0 {
					end = m[1] + j
				}
				l = l[:m[0]] + "\x1b[7m" + ansi.Strip(l[m[0]:end]) + "\x1b[27m" + l[end:]
				n++
				break // the offsets are stale now
			}
			n++
		}
		l = markRE.ReplaceAllString(l, "")
		out[i] = linkOpen.ReplaceAllStringFunc(l, func(seq string) string {
			if url := linkOpen.FindStringSubmatch(seq)[1]; url == "" || webLink(url) {
				return seq
			}
			return ""
		})
	}
	return out
}

func webLink(dest string) bool {
	d := strings.ToLower(dest)
	return strings.HasPrefix(d, "http://") || strings.HasPrefix(d, "https://") || strings.HasPrefix(d, "mailto:")
}

var imageExts = map[string]bool{".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true, ".svg": true}

// describe says where a link goes, for the status line.
func describe(dest string) string {
	if t := wiki.LinkTarget(dest); t != "" {
		return oneLine(t)
	}
	if !webLink(dest) && imageExts[strings.ToLower(path.Ext(dest))] {
		return fmt.Sprintf("image %s", oneLine(dest))
	}
	return oneLine(dest)
}
