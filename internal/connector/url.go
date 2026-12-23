package connector

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/JohannesKaufmann/html-to-markdown/v2/converter"
	"github.com/JohannesKaufmann/html-to-markdown/v2/plugin/base"
	"github.com/JohannesKaufmann/html-to-markdown/v2/plugin/commonmark"
	"github.com/JohannesKaufmann/html-to-markdown/v2/plugin/table"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
	"golang.org/x/net/html/charset"
)

// URL is the built-in url connector (ADR 0012). Its target is one web page, pulled
// as markdown. It requests nothing until Pull, which only an approved host reaches.
//
// Upgrading the converter can change its output, which makes converted sources
// pending again.
type URL struct{}

const (
	urlFile  = "page.md"
	maxBytes = 10 << 20
)

// urlRecord holds the validators of the response the content came from, which is
// the page itself, or the markdown version at Markdown.
type urlRecord struct {
	Markdown     string `json:"markdown,omitempty"`
	ETag         string `json:"etag,omitempty"`
	LastModified string `json:"last_modified,omitempty"`
}

func (URL) Describe() (Description, error) {
	return Description{Protocol: Protocol, SourceKind: "url", Summary: "One web page: an http or https URL"}, nil
}

func parseURL(target string) (*url.URL, error) {
	u, err := url.Parse(target)
	switch {
	case err != nil:
		return nil, fmt.Errorf("url target %q: %w", target, err)
	case u.Scheme != "http" && u.Scheme != "https" || u.Hostname() == "":
		return nil, fmt.Errorf("%q isn't an http or https URL", target)
	case u.User != nil:
		return nil, fmt.Errorf("%q holds a user name; pages behind a login need a connector", target)
	// A lookalike letter from another alphabet would fool whoever approves the host.
	case strings.ContainsFunc(u.Host, func(r rune) bool { return r > unicode.MaxASCII }):
		return nil, fmt.Errorf("write the host of %q in its ASCII (punycode) form", target)
	}
	return u, nil
}

// hostOf is u's host, with its port unless that's the scheme's own.
func hostOf(u *url.URL) string {
	host, port := strings.ToLower(u.Hostname()), u.Port()
	if port == "" || u.Scheme == "http" && port == "80" || u.Scheme == "https" && port == "443" {
		if strings.Contains(host, ":") { // IPv6
			return "[" + host + "]"
		}
		return host
	}
	return net.JoinHostPort(host, port)
}

// stays reports whether a request for from may go on to to: same host, no downgrade.
func stays(from, to *url.URL) bool {
	return (to.Scheme == "https" || to.Scheme == from.Scheme) && hostOf(to) == hostOf(from)
}

// ApprovalScope is the host: one approval covers every page on it.
func (URL) ApprovalScope(target string) (string, error) {
	u, err := parseURL(target)
	if err != nil {
		return "", err
	}
	return hostOf(u), nil
}

func (c URL) ApprovalText(target string) (string, error) {
	host, err := c.ApprovalScope(target)
	if err != nil {
		return "", err
	}
	return "requests to any page on " + host, nil
}

// Preview takes the title from the URL, as nothing may be requested before approval.
func (URL) Preview(req Request) (Preview, error) {
	u, err := parseURL(req.Target)
	if err != nil {
		return Preview{}, err
	}
	title := path.Base(u.Path)
	// Every llms.txt has the same name, so its site and folder tell them apart.
	if title == "llms.txt" {
		title = strings.Join(append([]string{u.Hostname()}, strings.FieldsFunc(path.Dir(u.Path), func(r rune) bool { return r == '/' || r == '.' })...), " ")
	} else if title = strings.Trim(strings.TrimSuffix(title, path.Ext(title)), "./ "); title == "" || title == "index" {
		title = u.Hostname()
	}
	return Preview{Title: title, Files: []string{urlFile}}, nil
}

func (URL) Pull(req Request) (Pull, error) {
	u, err := parseURL(req.Target)
	if err != nil {
		return Pull{}, err
	}
	var was urlRecord
	if len(req.PullRecord) > 0 {
		if err := json.Unmarshal(req.PullRecord, &was); err != nil {
			return Pull{}, fmt.Errorf("pull record: %w", err)
		}
	}
	unchanged := Pull{PullRecord: req.PullRecord}

	first := was
	if was.Markdown != "" {
		first = urlRecord{} // the page is needed whole, to see what it advertises now
	}
	res, err := fetch(u, first)
	if err != nil || res == nil {
		return unchanged, err
	}

	var rec urlRecord
	var text []byte
	switch res.mediaType {
	case "text/markdown", "text/x-markdown", "text/plain":
		text = res.body
	case "text/html", "application/xhtml+xml":
		doc, err := html.Parse(bytes.NewReader(res.body))
		if err != nil {
			return Pull{}, err
		}
		alt := markdownVersion(doc, res.url)
		if alt == nil {
			if text, err = convert(doc, res.url); err != nil {
				return Pull{}, err
			}
			break
		}
		rec.Markdown = alt.String()
		var last urlRecord
		if was.Markdown == rec.Markdown {
			last = was
		}
		if res, err = fetch(alt, last); err != nil || res == nil {
			return unchanged, err
		}
		if res.mediaType == "text/html" {
			return Pull{}, fmt.Errorf("%s is advertised as markdown but answers with HTML", alt)
		}
		text = res.body
	default:
		return Pull{}, fmt.Errorf("%s is %q, not a web page or text", res.url, res.mediaType)
	}
	if !utf8.Valid(text) {
		return Pull{}, fmt.Errorf("%s isn't UTF-8 text", res.url)
	}
	if len(bytes.TrimSpace(text)) == 0 {
		return Pull{}, fmt.Errorf("%s has no text; a page built by JavaScript often hasn't", res.url)
	}
	rec.ETag, rec.LastModified = res.etag, res.lastModified
	b, err := json.Marshal(rec)
	if err != nil {
		return Pull{}, err
	}
	return Pull{Complete: true, PullRecord: b}, os.WriteFile(filepath.Join(req.Dir, urlFile), text, 0o644)
}

// Fetch returns the page at target as markdown, converted as a url source's pull
// would. The caller checks that target's host is approved.
func Fetch(target string) ([]byte, error) {
	dir, err := os.MkdirTemp("", "loremd-fetch-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	if _, err := (URL{}).Pull(Request{Target: target, Dir: dir}); err != nil {
		return nil, err
	}
	return os.ReadFile(filepath.Join(dir, urlFile))
}

type response struct {
	url                *url.URL // after redirects
	mediaType          string
	body               []byte // UTF-8, if the response's charset is known
	etag, lastModified string
}

// fetch gets u, conditionally on last's validators. It returns nil and no error
// when the server says nothing changed.
func fetch(u *url.URL, last urlRecord) (*response, error) {
	req, err := http.NewRequest(http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "loremd")
	req.Header.Set("Accept", "text/markdown, text/html;q=0.9, text/plain;q=0.8")
	conditional := false
	for header, v := range map[string]string{"If-None-Match": last.ETag, "If-Modified-Since": last.LastModified} {
		if v != "" {
			req.Header.Set(header, v)
			conditional = true
		}
	}
	client := &http.Client{Timeout: time.Minute, CheckRedirect: func(next *http.Request, via []*http.Request) error {
		if !stays(u, next.URL) {
			return fmt.Errorf("redirected to %q, off the approved host", next.URL.Redacted())
		}
		if len(via) >= 10 {
			return errors.New("too many redirects")
		}
		return nil
	}}
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNotModified && conditional {
		return nil, nil
	}
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s answered %s", u, res.Status)
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if len(body) > maxBytes {
		return nil, fmt.Errorf("%s is over %d MiB", u, maxBytes>>20)
	}
	contentType := res.Header.Get("Content-Type")
	if contentType == "" {
		contentType = http.DetectContentType(body)
	}
	mediaType, params, err := mime.ParseMediaType(contentType)
	if err != nil {
		return nil, fmt.Errorf("%s: content type %q: %w", u, contentType, err)
	}
	// Only convert what isn't UTF-8 already: guessing can mangle text that is.
	if !utf8.Valid(body) && (params["charset"] != "" || mediaType == "text/html") {
		r, err := charset.NewReader(bytes.NewReader(body), contentType)
		if err != nil {
			return nil, err
		}
		if body, err = io.ReadAll(r); err != nil {
			return nil, err
		}
	}
	return &response{res.Request.URL, mediaType, body, res.Header.Get("ETag"), res.Header.Get("Last-Modified")}, nil
}

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

// markdownVersion is the markdown version doc advertises on its own host, or nil.
func markdownVersion(doc *html.Node, page *url.URL) *url.URL {
	for n := range doc.Descendants() {
		if n.DataAtom != atom.Link || !strings.EqualFold(attr(n, "type"), "text/markdown") ||
			!slices.Contains(strings.Fields(strings.ToLower(attr(n, "rel"))), "alternate") || attr(n, "href") == "" {
			continue
		}
		if alt, err := page.Parse(attr(n, "href")); err == nil && alt.User == nil && stays(page, alt) {
			return alt
		}
	}
	return nil
}

// elements lists the outermost elements of one type under n.
func elements(n *html.Node, a atom.Atom) []*html.Node {
	if n.DataAtom == a {
		return []*html.Node{n}
	}
	var found []*html.Node
	for c := range n.ChildNodes() {
		found = append(found, elements(c, a)...)
	}
	return found
}

// convert turns the page's <main>, or else its <article>s, into markdown.
func convert(doc *html.Node, page *url.URL) ([]byte, error) {
	content := elements(doc, atom.Main)
	if content == nil {
		content = elements(doc, atom.Article)
	}
	if content == nil {
		return nil, fmt.Errorf("%s has no <main> or <article> to convert", page)
	}
	conv := converter.NewConverter(converter.WithPlugins(base.NewBasePlugin(), commonmark.NewCommonmarkPlugin(), table.NewTablePlugin()))
	var parts [][]byte
	for _, n := range content {
		for _, nav := range elements(n, atom.Nav) {
			nav.Parent.RemoveChild(nav)
		}
		b, err := conv.ConvertNode(n, converter.WithDomain(page.Scheme+"://"+page.Host))
		if err != nil {
			return nil, err
		}
		if b = bytes.TrimSpace(b); len(b) > 0 {
			parts = append(parts, b)
		}
	}
	if parts == nil {
		return nil, nil
	}
	return append(bytes.Join(parts, []byte("\n\n")), '\n'), nil
}
