package wiki

import (
	"slices"
	"strings"
	"testing"
)

func TestSplitAtHeadings(t *testing.T) {
	for name, c := range map[string]struct {
		text  string
		limit int
		want  []string
	}{
		"fits":                     {"# A\nx\n", 6, []string{"# A\nx\n"}},
		"last heading that fits":   {"# A\n1\n# B\n2\n# C\n3\n", 13, []string{"# A\n1\n# B\n2\n", "# C\n3\n"}},
		"no heading, at a line":    {"aaa\nbbb\nccc\n", 9, []string{"aaa\nbbb\n", "ccc\n"}},
		"no line, at a character":  {"aéé", 4, []string{"aé", "é"}},
		"heading in a fence isn't": {"a\n```\n# no\n```\n# B\nb\n", 16, []string{"a\n```\n# no\n```\n", "# B\nb\n"}},
		"limit under a character":  {"éé", 1, []string{"é", "é"}},
	} {
		got := splitAtHeadings(c.text, c.limit)
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: got %q, want %q", name, got, c.want)
		}
		if strings.Join(got, "") != c.text {
			t.Errorf("%s: parts don't add up to the text", name)
		}
	}
}
