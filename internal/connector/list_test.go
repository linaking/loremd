package connector

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestList(t *testing.T) {
	old := describeTimeout
	t.Cleanup(func() { describeTimeout = old })
	describeTimeout = 2 * time.Second

	marker := filepath.Join(t.TempDir(), "ran")
	ran := "touch " + marker + `; echo '{"protocol":1}'`
	want := []Listed{
		{"git", "built-in", 1, "ok"},
		{"command", "built-in", 1, "ok"},
		{"file", "built-in", 1, "ok"},
		{"url", "built-in", 1, "ok"},
		{"graphify", "built-in", 1, "ok"},
	}
	// Each script goes to the front of PATH, so the later "twice" wins.
	shadowed := script(t, "twice", ran)
	for _, c := range []struct {
		kind, body string
		protocol   int
		status     string
	}{
		{"a-ok", `echo '{"protocol":1}'; echo s3cret >&2`, 1, "ok"},
		{"b-norun", "", 0, "rejected: can't be run"},
		{"c-exit", `echo '{"protocol":1}'; echo s3cret >&2; exit 3`, 0, "rejected: exited with an error"},
		{"d-own-error", `echo '{"error":"s3cret"}'; exit 1`, 0, "rejected: exited with an error"},
		{"e-hangs", `echo s3cret; exec sleep 60`, 0, "rejected: no answer within 2s"},
		{"f-invalid", `echo s3cret`, 0, "rejected: invalid answer"},
		{"g-error-exit-0", `echo '{"error":"s3cret"}'`, 0, "rejected: invalid answer"},
		{"git", ran, 0, "shadowed by built-in"},
		{"h-version", `echo '{"protocol":2,"summary":"s3cret"}'`, 2, "rejected: unsupported protocol version (this loremd supports 1)"},
		{"twice", `echo '{"protocol":1}'`, 1, "ok"},
	} {
		path := script(t, c.kind, c.body)
		if c.kind == "b-norun" {
			if err := os.WriteFile(path, []byte("#!/no/such/interpreter\n"), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		want = append(want, Listed{c.kind, path, c.protocol, c.status})
	}
	want = append(want, Listed{"twice", shadowed, 0, "shadowed by " + want[len(want)-1].Origin})
	// A directory on PATH twice doesn't shadow itself.
	t.Setenv("PATH", os.Getenv("PATH")+string(os.PathListSeparator)+filepath.Dir(shadowed))

	got := List()
	if !slices.Equal(got, want) {
		t.Errorf("got:\n%v\nwant:\n%v", got, want)
	}
	for _, l := range got {
		if strings.Contains(l.Status, "s3cret") {
			t.Errorf("a candidate's output leaked: %+v", l)
		}
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("a shadowed candidate was run")
	}
}

// Go won't run an executable found through a relative PATH entry, and add won't
// look past it, so the list says the same.
func TestListRelativePATHEntry(t *testing.T) {
	path := script(t, "x", `echo '{"protocol":1}'`)
	t.Chdir(filepath.Dir(path))
	t.Setenv("PATH", "."+string(os.PathListSeparator)+os.Getenv("PATH"))
	got := List()[len(sourceKinds):]
	want := []Listed{
		{"x", filepath.Base(path), 0, "rejected: can't be run"},
		{"x", path, 0, "shadowed by " + filepath.Base(path)},
	}
	if !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if _, err := Get("x"); err == nil || !strings.Contains(err.Error(), "relative") {
		t.Errorf("Get: %v", err)
	}
}
