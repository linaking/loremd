package cli_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestAURLSourceNeedsItsHostApproved(t *testing.T) {
	approvalEnv(t)
	dir := newWiki(t, "w")
	var requests atomic.Int32
	var body atomic.Value
	body.Store("one")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, "<main>"+body.Load().(string)+"</main>")
	}))
	defer srv.Close()

	out := mustRun(t, "add", "url", srv.URL+"/docs/arch/", "--wiki", dir, "--once", "--yes")
	if !strings.Contains(out, "Added sum-arch without pulling it") || requests.Load() != 0 {
		t.Fatalf("unapproved add made %d requests:\n%s", requests.Load(), out)
	}
	screen, answer, wait := startCLI(t, "pull", "sum-arch", "--wiki", dir)
	answer(approvalPrompt, "y\r")
	wait()
	raw := filepath.Join(dir, "raw", "sum-arch", "page.md")
	if got := read(t, raw); got != "one\n" {
		t.Fatalf("raw = %q; output:\n%q", got, screen())
	}

	// Another page on the host pulls without a prompt.
	mustRun(t, "add", "url", srv.URL+"/other", "--wiki", dir, "--once", "--yes")
	if got := read(t, filepath.Join(dir, "raw", "sum-other", "page.md")); got != "one\n" {
		t.Errorf("raw of the second page = %q", got)
	}
	if got := batchOf(mustRun(t, "ingest", "--print", "--wiki", dir)); got != "sum-arch/page.md sum-other/page.md" {
		t.Errorf("ingest batch = %q", got)
	}
	mustRun(t, "commit", "--wiki", dir) // ingested
	if out := mustRun(t, "pull", "sum-arch", "--wiki", dir); !strings.Contains(out, "Nothing new from sum-arch") {
		t.Errorf("unchanged pull:\n%s", out)
	}
	if out := mustRun(t, "ingest", "--print", "--wiki", dir); out != "Nothing is pending.\n" {
		t.Errorf("after an unchanged pull:\n%s", out)
	}
	body.Store("two")
	if out := mustRun(t, "pull", "sum-arch", "--wiki", dir); !strings.Contains(out, "Pulled sum-arch") || read(t, raw) != "two\n" {
		t.Errorf("changed pull:\n%s", out)
	}
	if got := batchOf(mustRun(t, "ingest", "--print", "--wiki", dir)); got != "sum-arch/page.md" {
		t.Errorf("after a changed pull, ingest batch = %q", got)
	}
	mustRun(t, "commit", "--wiki", dir)
	body.Store("")
	if _, err := run(t, "pull", "sum-arch", "--wiki", dir); err == nil || read(t, raw) != "two\n" {
		t.Errorf("empty page: err = %v, raw = %q", err, read(t, raw))
	}
}
