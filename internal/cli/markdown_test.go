package cli

import (
	"strings"
	"testing"
	"unicode"

	"github.com/charmbracelet/x/ansi"
)

func TestListCitations(t *testing.T) {
	in := "One.[^b][^a] `x[^a]` [^none]\n\n```\n[^a]: code\n```\n\n[^a]: Source: [A](a.md)\n\n[^b]: Stated by Ada,\n    2026-12-18"
	want := "One.¹ ² `x[^a]` [^none]\n\n```\n[^a]: code\n```\n\n## Citations\n\n1. Stated by Ada, 2026-12-18\n2. Source: [A](a.md)\n"
	if got := listCitations(in); got != want {
		t.Errorf("got %q\nwant %q", got, want)
	}
}

func TestRenderedMarkdownSendsNoControlSequences(t *testing.T) {
	var in strings.Builder
	for _, esc := range []string{"&#27;", "&#x1b;", "&#27", "&#x9b;", "&amp;#27;", "\x1b"} {
		s := esc + "[8mX"
		for _, f := range []string{"# %", "%", "`%`", "```\n%\n```", "~~%~~", "**%**", "[%](%)", "![%](%)", "<https://a.b/%>", "| % |\n|---|\n| [%](%) |", "<div>%</div>", "a <b>%</b>", "- [ ] %", "t\n: %", "x[^1]\n\n[^1]: %"} {
			in.WriteString(strings.ReplaceAll(f, "%", s) + "\n\n")
		}
	}
	out, err := renderMarkdown(in.String(), 80)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "\x1b[8m") || strings.ContainsFunc(ansi.Strip(out), func(r rune) bool { return unicode.IsControl(r) && r != '\n' }) {
		t.Errorf("%q", out)
	}
	out, err = renderMarkdown("a & b, [q](https://a.b/?x=1&y=2)", 80)
	if got := ansi.Strip(out); err != nil || !strings.Contains(got, "a & b") || !strings.Contains(got, "?x=1&y=2") {
		t.Errorf("ampersands: %v %q", err, got)
	}
}
