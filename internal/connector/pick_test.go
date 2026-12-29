package connector

import "testing"

func TestPickedTargets(t *testing.T) {
	for _, tc := range []struct {
		picks []string
		want  string // empty: refused
	}{
		{[]string{"/a/x[1].md"}, "/a/x[1].md"}, // read literally
		{[]string{"/a/b/c.md", "/a/d"}, "/a/{b/c.md,d}"},
		{[]string{"/a/d", "/a/d/e"}, "/a/{d,d/e}"},
		{[]string{"/x", "/y/z"}, "/{x,y/z}"},
		{[]string{"/a/b,c", "/a/d"}, ""},
		{[]string{"/a/x[1].md", "/a/d"}, ""},
		{[]string{"/a[1]/b", "/a[1]/c"}, ""},
	} {
		if got, err := FileTarget(tc.picks); got != tc.want || (err == nil) != (tc.want != "") {
			t.Errorf("FileTarget(%q) = %q, %v; want %q", tc.picks, got, err, tc.want)
		}
	}
	for _, tc := range []struct {
		picks []string
		want  string
	}{
		{[]string{""}, "/r"},
		{[]string{"docs"}, "/r//docs"},
		{[]string{"docs/a,b.md"}, "/r//docs/a,b.md"},
		{[]string{"docs/a.md", "src/b"}, "/r//{docs/a.md,src/b}"},
		{[]string{"docs/a", "docs/b"}, "/r//docs/{a,b}"},
		{[]string{"a{b}"}, ""},
		{[]string{"d[1]/x"}, ""},
		{[]string{"a,b", "c"}, ""},
	} {
		if got, err := CheckoutTarget("/r", tc.picks); got != tc.want || (err == nil) != (tc.want != "") {
			t.Errorf("CheckoutTarget(%q) = %q, %v; want %q", tc.picks, got, err, tc.want)
		}
	}
}
