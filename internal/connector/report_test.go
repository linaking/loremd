package connector

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// A second tool needs only its entry in the table.
func TestASecondReportTool(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	fake := reportTool{kind: "fake", dir: "fake-out", files: []string{"a.md", "b.md"}, title: "Fake report", missing: "run fake first"}
	connectors, kinds := register(append(slices.Clone(reportTools), fake))
	c := connectors["fake"]
	if c == nil || !slices.Contains(kinds, "fake") || !slices.Contains(kinds, "graphify") {
		t.Fatalf("not registered: %q", kinds)
	}
	put(t, filepath.Join(home, "foo/fake-out/a.md"), "a")
	put(t, filepath.Join(home, "foo/fake-out/b.md"), "b")

	p, err := c.Preview(Request{Target: "~/foo/"})
	if err != nil || p.Title != "Fake report foo" || !slices.Equal(p.Files, fake.files) {
		t.Errorf("preview: %q %q, %v", p.Title, p.Files, err)
	}
	text, err := c.(Approvable).ApprovalText("~/foo")
	if want := home + "/foo/fake-out/a.md, " + home + "/foo/fake-out/b.md"; err != nil || text != want {
		t.Errorf("approval text: %q, %v; want %q", text, err, want)
	}
	dir := t.TempDir()
	if _, err := c.Pull(Request{Target: "~/foo", Dir: dir}); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "b.md")); err != nil || string(b) != "b" {
		t.Errorf("pulled %q, %v", b, err)
	}
}

func TestReportRefusals(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	put(t, filepath.Join(home, "secret/GRAPH_REPORT.md"), "secret")
	put(t, filepath.Join(home, "empty/graphify-out/graph.json"), "{}")
	put(t, filepath.Join(home, "binary/graphify-out/GRAPH_REPORT.md"), "\xff\xfe")
	for link, to := range map[string]string{
		"linkeddir/graphify-out":                  "secret",
		"linkedfile/graphify-out/GRAPH_REPORT.md": "secret/GRAPH_REPORT.md",
	} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(home, link)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join(home, to), filepath.Join(home, link)); err != nil {
			t.Fatal(err)
		}
	}
	for target, want := range map[string]string{
		"~/gone":       "run graphify in the project first",
		"~/empty":      "run graphify in the project first",
		"~/linkeddir":  "symlinks",
		"~/linkedfile": "symlinks",
		"~/binary":     "UTF-8",
		"linkeddir":    "absolute path",
	} {
		c := builtins["graphify"]
		if _, err := c.Preview(Request{Target: target}); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("preview %q: %v, want %q", target, err, want)
		}
		if _, err := c.Pull(Request{Target: target, Dir: t.TempDir()}); err == nil {
			t.Errorf("pull %q succeeded", target)
		}
	}
}
