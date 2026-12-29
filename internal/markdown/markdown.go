// Package markdown styles Markdown for a terminal, for the commands and the app.
package markdown

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"charm.land/glamour/v2"
	gansi "charm.land/glamour/v2/ansi"
	"github.com/linaking/loremd/v2/internal/ops"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/text"
)

// Render styles md for a terminal width columns wide.
func Render(md string, width int) (string, error) {
	out, err := Glamour(ListCitations(ops.Printable(md)), width)
	return strings.Trim(out, "\n"), err
}

// Glamour renders md, which must hold no control characters, with the shared style.
func Glamour(md string, width int, options ...glamour.TermRendererOption) (string, error) {
	options = append([]glamour.TermRendererOption{glamour.WithStyles(style), glamour.WithWordWrap(width)}, options...)
	r, err := glamour.NewTermRenderer(options...)
	if err != nil {
		return "", err
	}
	// glamour decodes entities, so "&#27;" would reach the terminal as an escape.
	// It never sees an "&": each one is hidden in a private-use rune until after.
	const amp = "\ue000"
	// It also unescapes backslashes in code, which would spoil math and diagrams.
	const backslash = "\ue001"
	src := []byte(strings.ReplaceAll(md, "&", amp))
	code := CodeRanges(src)
	for _, c := range code {
		for i := c.Start; i < c.Stop; i++ {
			if src[i] == '\\' {
				src[i] = 0
			}
		}
	}
	out, err := r.Render(strings.ReplaceAll(string(src), "\x00", backslash))
	if err != nil {
		return "", err
	}
	// A link's URL comes back percent-encoded.
	return strings.NewReplacer(amp, "&", "%EE%80%80", "&", backslash, `\`).Replace(out), nil
}

var (
	noteRefRE = regexp.MustCompile(`\[\^([^\]\s]+)\]`)
	noteDefRE = regexp.MustCompile(`^ {0,3}\[\^([^\]\s]+)\]:\s*(.*)$`)
)

// ListCitations rewrites footnotes, which glamour doesn't parse (charmbracelet/glamour#547),
// as superscript numbers and a list of citations. Code is left alone.
func ListCitations(md string) string {
	code := CodeRanges([]byte(md))
	inCode := func(i int) bool {
		for _, c := range code {
			if i >= c.Start && i < c.Stop {
				return true
			}
		}
		return false
	}

	type bodyLine struct {
		at   int // its offset in md
		text string
	}
	var body []bodyLine
	var labels []string
	defs := map[string]string{}
	last, at := "", 0 // the definition a line may continue, and the line's offset
	for _, line := range strings.SplitAfter(md, "\n") {
		start := at
		at += len(line)
		line = strings.TrimSuffix(line, "\n")
		if m := noteDefRE.FindStringSubmatch(line); m != nil && !inCode(start+strings.IndexByte(line, '[')) {
			last = m[1]
			if _, ok := defs[last]; !ok {
				labels = append(labels, last)
			}
			defs[last] = m[2]
			continue
		}
		if last != "" && strings.TrimSpace(line) != "" && (line[0] == ' ' || line[0] == '\t') {
			defs[last] += " " + strings.TrimSpace(line)
			continue
		}
		last = ""
		body = append(body, bodyLine{start, line})
	}
	if len(labels) == 0 {
		return md
	}

	// Numbers go by first reference; a definition nothing refers to comes last.
	numbers := map[string]int{}
	var cited []string
	number := func(label string) int {
		if numbers[label] == 0 {
			cited = append(cited, label)
			numbers[label] = len(cited)
		}
		return numbers[label]
	}
	lines := make([]string, len(body))
	for i, l := range body {
		var b strings.Builder
		end := 0
		for _, m := range noteRefRE.FindAllStringSubmatchIndex(l.text, -1) {
			label := l.text[m[2]:m[3]]
			if _, ok := defs[label]; !ok || inCode(l.at+m[0]) {
				continue
			}
			b.WriteString(l.text[end:m[0]])
			if end > 0 && end == m[0] {
				b.WriteString(" ")
			}
			b.WriteString(superscript(number(label)))
			end = m[1]
		}
		b.WriteString(l.text[end:])
		lines[i] = b.String()
	}
	for _, label := range labels {
		number(label)
	}
	out := strings.TrimRight(strings.Join(lines, "\n"), "\n") + "\n\n## Citations\n\n"
	for i, label := range cited {
		out += fmt.Sprintf("%d. %s\n", i+1, defs[label])
	}
	return out
}

func superscript(n int) string {
	digits := []rune("⁰¹²³⁴⁵⁶⁷⁸⁹")
	var b strings.Builder
	for _, d := range strconv.Itoa(n) {
		b.WriteRune(digits[d-'0'])
	}
	return b.String()
}

// CodeRanges are the byte ranges of md's code blocks and code spans, as glamour parses them.
func CodeRanges(md []byte) []text.Segment {
	var code []text.Segment
	doc := goldmark.New(goldmark.WithExtensions(extension.GFM, extension.DefinitionList)).Parser().Parse(text.NewReader(md))
	ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch n.Kind() {
		case ast.KindFencedCodeBlock, ast.KindCodeBlock:
			for i := range n.Lines().Len() {
				code = append(code, n.Lines().At(i))
			}
		case ast.KindCodeSpan:
			for c := n.FirstChild(); c != nil; c = c.NextSibling() {
				if t, ok := c.(*ast.Text); ok {
					code = append(code, t.Segment)
				}
			}
		}
		return ast.WalkContinue, nil
	})
	return code
}

// style keeps to the 16 ANSI colors, like the shared styles (ADR 0003).
var style = func() gansi.StyleConfig {
	on, two := true, uint(2)
	color := func(c string) gansi.StylePrimitive { return gansi.StylePrimitive{Color: &c} }
	bold := gansi.StylePrimitive{Bold: &on}
	heading := color("4")
	heading.Bold, heading.BlockSuffix = &on, "\n"
	link := color("6")
	link.Underline = &on
	return gansi.StyleConfig{
		Heading:        gansi.StyleBlock{StylePrimitive: heading},
		BlockQuote:     gansi.StyleBlock{Indent: new(uint(1)), IndentToken: new("│ ")},
		List:           gansi.StyleList{LevelIndent: 2},
		Item:           gansi.StylePrimitive{BlockPrefix: "• "},
		Enumeration:    gansi.StylePrimitive{BlockPrefix: ". "},
		Task:           gansi.StyleTask{Ticked: "[x] ", Unticked: "[ ] "},
		Strong:         bold,
		Emph:           gansi.StylePrimitive{Italic: &on},
		Strikethrough:  gansi.StylePrimitive{CrossedOut: &on},
		HorizontalRule: gansi.StylePrimitive{Format: "\n--------\n"},
		Link:           link,
		LinkText:       bold,
		Code:           gansi.StyleBlock{StylePrimitive: color("2")},
		CodeBlock:      gansi.StyleCodeBlock{StyleBlock: gansi.StyleBlock{Margin: &two}},
	}
}()
