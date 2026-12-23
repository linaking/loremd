package cli_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestAnIndexSourceIsPulledButNeverIngested(t *testing.T) {
	env(t)
	links := "# Docs\n\n> All about\n> payments.\n\n- [Refunds](/refunds)\n"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/llms.txt":
			w.Header().Set("Content-Type", "text/plain")
			io.WriteString(w, links)
		case "/refunds":
			w.Header().Set("Content-Type", "text/html")
			io.WriteString(w, "<main><h1>Refunds</h1></main>")
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	dir := newWiki(t, "w")

	if out := mustRun(t, "query", "--print", "Refunds?", "--wiki", dir); strings.Contains(out, "\n# Indexes\n") {
		t.Errorf("a wiki without an index lists one:\n%s", out)
	}
	if out, err := run(t, "fetch", srv.URL+"/refunds", "--wiki", dir); err == nil {
		t.Errorf("fetched with no url source:\n%s", out)
	}

	// An llms.txt is offered as an index, and Enter takes that.
	screen, answer, wait := startCLI(t, "add", "url", srv.URL+"/llms.txt", "--wiki", dir, "--every", "4w", "--proposed=false", "--yes", "--name", "Docs")
	answer("index of links", "\r")
	answer(approvalPrompt, "y\r")
	wait()
	page := read(t, filepath.Join(dir, "summary", "sum-Docs.md"))
	for _, want := range []string{"index: true\n", "Docs: All about payments."} {
		if !strings.Contains(page, want) {
			t.Fatalf("summary page lacks %q:\n%s\n%q", want, page, screen())
		}
	}
	mustRun(t, "add", "url", srv.URL+"/refunds", "--wiki", dir, "--once", "--yes", "--name", "Refunds")

	out := mustRun(t, "query", "--print", "Refunds?", "--wiki", dir)
	_, listed, _ := strings.Cut(out, "\n# Indexes\n")
	listed, _, _ = strings.Cut(listed, "# Instructions")
	if !strings.Contains(listed, "sum-Docs: Docs: All about payments. (from "+srv.URL+"/llms.txt, saved at raw/sum-docs/page.md)") || strings.Contains(listed, "sum-Refunds") {
		t.Errorf("# Indexes:\n%s", listed)
	}
	out = mustRun(t, "ingest", "--print", "--wiki", dir)
	if strings.Contains(out, "raw/sum-docs/") || !strings.Contains(out, "raw/sum-refunds/") {
		t.Errorf("ingest:\n%s", out)
	}
	mustRun(t, "commit", "--abort", "--wiki", dir)
	mustRun(t, "lint", "--wiki", dir)

	// A followed index is pulled again when due.
	links += "- [Payouts](/payouts)\n"
	summary := filepath.Join(dir, "summary", "sum-Docs.md")
	write(t, summary, strings.Replace(read(t, summary), "pulled: "+today(), "pulled: 2000-01-01", 1))
	mustRun(t, "pull", "--due", "--wiki", dir)
	if got := read(t, filepath.Join(dir, "raw", "sum-docs", "page.md")); got != links {
		t.Errorf("index not pulled again:\n%s", got)
	}

	before := commitCount(t, dir)
	if out := mustRun(t, "fetch", srv.URL+"/refunds", "--wiki", dir); !strings.Contains(out, "# Refunds") {
		t.Errorf("fetch:\n%s", out)
	}
	if commitCount(t, dir) != before {
		t.Error("fetch committed")
	}
	clean(t, dir)
	other := strings.Replace(srv.URL, "127.0.0.1", "localhost", 1)
	if out, err := run(t, "fetch", other+"/refunds", "--wiki", dir); err == nil {
		t.Errorf("fetched another host:\n%s", out)
	}
	// A pushed source's host still needs this machine's approval.
	write(t, filepath.Join(dir, "summary", "sum-Pushed.md"), "---\nkind: summary\nconnector: url\ntarget: "+other+"/llms.txt\n---\n")
	if out, err := run(t, "fetch", other+"/refunds", "--wiki", dir); err == nil || !strings.Contains(err.Error(), "isn't approved") {
		t.Errorf("fetched an unapproved host: %v\n%s", err, out)
	}
}

func TestQueryOffersToAddAndIngestAPageAnIndexLinksTo(t *testing.T) {
	env(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/markdown")
		io.WriteString(w, "# Docs\n")
	}))
	defer srv.Close()
	dir := newWiki(t, "w")
	_, answer, wait := startCLI(t, "add", "url", srv.URL+"/llms.txt", "--wiki", dir, "--every", "4w", "--proposed=false", "--index", "--yes", "--name", "Docs")
	answer(approvalPrompt, "y\r")
	wait()

	link := srv.URL + "/refunds"
	useAgent(t, `if grep -q '# Instructions: query' "$doc"; then
echo 'The wiki doesn'\''t answer this. `+"`"+link+"`"+` covers it. Ingest it?'
else
echo 'It covers refunds.' >> "$LOREMD_WIKI/summary/sum-refunds.md"
fi`)

	// With no terminal, it says how.
	if out := mustRun(t, "query", "Refunds?", "--wiki", dir); !strings.Contains(out, "loremd add url '"+link+"'") {
		t.Errorf("query:\n%s", out)
	}

	screen, answer, wait := startCLI(t, "query", "Refunds?", "--wiki", dir)
	answer("as a source and ingest it?", "y")
	answer("Pull again every", "\r")
	answer("proposed change", "\r")
	answer("Page title", "\r")
	answer("Add it as", "y")
	wait()
	if got := inHead(t, dir, "raw/sum-refunds"); got != "raw/sum-refunds/page.md\n" {
		t.Fatalf("not added: %q\n%q", got, screen())
	}
	if page := read(t, filepath.Join(dir, "summary", "sum-refunds.md")); !strings.Contains(page, "It covers refunds.") || !strings.Contains(page, "page.md: ") {
		t.Errorf("not ingested:\n%s\n%q", page, screen())
	}
	clean(t, dir)
}

func TestIndexFlagsAreOnlyForURLSources(t *testing.T) {
	env(t)
	dir := newWiki(t, "w")
	for _, args := range [][]string{
		{"git", "https://git.test/x", "--index"},
		{"url", "https://example.com/llms.txt", "--description", "x"},
	} {
		if out, err := run(t, append([]string{"add", "--wiki", dir, "--once", "--yes"}, args...)...); err == nil {
			t.Errorf("add %v succeeded:\n%s", args, out)
		}
	}
}
