package connector

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// pullURL pulls target and returns the page written, or "" when nothing was.
func pullURL(t *testing.T, target string, last json.RawMessage) (string, json.RawMessage, error) {
	t.Helper()
	dir := t.TempDir()
	res, err := URL{}.Pull(Request{Target: target, Dir: dir, PullRecord: last})
	b, readErr := os.ReadFile(filepath.Join(dir, urlFile))
	if readErr != nil && !os.IsNotExist(readErr) {
		t.Fatal(readErr)
	}
	return string(b), res.PullRecord, err
}

func TestURLPullsAPageAsMarkdown(t *testing.T) {
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("requested another host")
	}))
	defer other.Close()
	pages := map[string][2]string{
		"/md":       {"text/markdown", "# As is <main>\n"},
		"/txt":      {"text/plain; charset=iso-8859-1", "caf\xe9\n"},
		"/main":     {"text/html", `<nav>Menu</nav><main><nav>Crumbs</nav><h1>Title</h1><p><a href="/x">link</a></p><table><tr><th>a</th></tr><tr><td>b</td></tr></table></main><footer>Foot</footer>`},
		"/articles": {"text/html", `<header>Head</header><article>One</article><article>Two</article>`},
		"/alt":      {"text/html", `<link rel="alternate" type="text/markdown" href="/md"><main>HTML</main>`},
		"/altaway":  {"text/html", `<link rel="alternate" type="text/markdown" href="` + other.URL + `/md"><main>HTML</main>`},
		"/althtml":  {"text/html", `<link rel="alternate" type="text/markdown" href="/main"><main>HTML</main>`},
		"/empty":    {"text/html", `<main><div id="app"></div></main>`},
		"/nomain":   {"text/html", `<body>Loose</body>`},
		"/pdf":      {"application/pdf", "%PDF"},
		"/blank":    {"text/markdown", " \n"},
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch p, ok := pages[r.URL.Path]; {
		case r.URL.Path == "/away":
			http.Redirect(w, r, other.URL+"/md", http.StatusFound)
		case r.URL.Path == "/moved":
			http.Redirect(w, r, "/md", http.StatusFound)
		case !ok:
			http.NotFound(w, r)
		default:
			w.Header().Set("Content-Type", p[0])
			io.WriteString(w, p[1])
		}
	}))
	defer srv.Close()

	for path, want := range map[string]string{
		"/md":       "# As is <main>\n",
		"/moved":    "# As is <main>\n",
		"/txt":      "café\n",
		"/alt":      "# As is <main>\n",
		"/altaway":  "HTML\n",
		"/articles": "One\n\nTwo\n",
		"/main":     "# Title\n\n[link](" + srv.URL + "/x)\n\n| a |\n|---|\n| b |\n",
	} {
		if got, _, err := pullURL(t, srv.URL+path, nil); err != nil || got != want {
			t.Errorf("%s = %q, %v; want %q", path, got, err, want)
		}
	}
	for path, want := range map[string]string{
		"/gone": "404", "/away": "off the approved host", "/empty": "no text", "/blank": "no text",
		"/nomain": "no <main>", "/pdf": "not a web page", "/althtml": "answers with HTML",
	} {
		if got, _, err := pullURL(t, srv.URL+path, nil); got != "" || err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s = %q, %v; want an error with %q", path, got, err, want)
		}
	}
}

func TestURLAsksOnlyForChanges(t *testing.T) {
	version := "1"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/alt" { // the page never changes, but its markdown version does
			w.Header().Set("ETag", `"page"`)
			if r.Header.Get("If-None-Match") != "" {
				t.Error("the page was asked for conditionally, hiding a new markdown version")
			}
			w.Header().Set("Content-Type", "text/html")
			io.WriteString(w, `<link rel="alternate" type="text/markdown" href="/md">`)
			return
		}
		w.Header().Set("ETag", `"`+version+`"`)
		if r.Header.Get("If-None-Match") == `"`+version+`"` {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("Content-Type", "text/markdown")
		io.WriteString(w, "v"+version)
	}))
	defer srv.Close()

	for _, path := range []string{"/md", "/alt"} {
		version = "1"
		_, rec, err := pullURL(t, srv.URL+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		if got, again, err := pullURL(t, srv.URL+path, rec); err != nil || got != "" || string(again) != string(rec) {
			t.Errorf("%s unchanged = %q, %s, %v", path, got, again, err)
		}
		version = "2"
		if got, _, err := pullURL(t, srv.URL+path, rec); err != nil || got != "v2" {
			t.Errorf("%s changed = %q, %v", path, got, err)
		}
	}
}

func TestURLApprovalIsPerHost(t *testing.T) {
	for target, want := range map[string]string{
		"https://Example.com/a?b#c":  "example.com",
		"http://example.com:80/":     "example.com",
		"https://example.com:8443/":  "example.com:8443",
		"http://[::1]/x":             "[::1]",
		"file:///etc/passwd":         "",
		"example.com/a":              "",
		"https://a@example.com/":     "",
		"https://ex\u0430mple.com/a": "",
	} {
		got, err := URL{}.ApprovalScope(target)
		if got != want || (err == nil) != (want != "") {
			t.Errorf("%s = %q, %v; want %q", target, got, err, want)
		}
	}
}

func TestURLPreviewTitle(t *testing.T) {
	for target, want := range map[string]string{
		"https://docs.datadoghq.com/llms.txt":     "docs.datadoghq.com",
		"https://docs.datadoghq.com/apm/llms.txt": "docs.datadoghq.com apm",
		"https://example.com/docs/setup.html":     "setup",
		"https://example.com/index.html":          "example.com",
	} {
		if p, err := (URL{}).Preview(Request{Target: target}); err != nil || p.Title != want {
			t.Errorf("%s: title %q, %v; want %q", target, p.Title, err, want)
		}
	}
}
