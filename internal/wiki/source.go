package wiki

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/linaking/loremd/v2/internal/connector"
	"go.yaml.in/yaml/v4"
)

const dateFormat = "2006-01-02"

// Source is a source as its summary page registers it (ADR 0002). Field order is
// the frontmatter order a new summary page gets.
type Source struct {
	Name     string `yaml:"-"`
	Path     string `yaml:"-"` // the summary page's absolute path
	PageKind string `yaml:"kind"`
	// Description is the summary page's one line. Ingest writes it, except for an index.
	Description string `yaml:"description,omitempty"`
	// SourceKind names the connector that pulls the source.
	SourceKind string `yaml:"connector,omitempty"`
	Target     string `yaml:"target,omitempty"`
	// Interval is "once" for a one-off source, else days or weeks: "7d", "4w".
	Interval string `yaml:"interval,omitempty"`
	Proposed bool   `yaml:"proposed"`
	// Index marks a link index, such as an llms.txt: pulled, never ingested (ADR 0013).
	Index bool   `yaml:"index,omitempty"`
	Raw   string `yaml:"raw"`
	// Pulled is the date of the last successful pull. A date, not a time, so
	// re-pulling unchanged content the same day makes no diff.
	Pulled string `yaml:"pulled,omitempty"`
	// PullRecord is the connector's opaque JSON, stored byte for byte.
	PullRecord string            `yaml:"pull_record,omitempty"`
	Ingested   map[string]string `yaml:"ingested"`
	// dropped maps each raw file of a source not yet adopted to where it lies now.
	dropped map[string]string
}

// SummaryPageKind is the built-in page kind that registers a source.
const SummaryPageKind = "summary"

// Sources reads every summary page.
func (w *Wiki) Sources() ([]*Source, error) {
	pages, err := w.pages()
	if err != nil {
		return nil, err
	}
	var srcs []*Source
	for _, p := range pages {
		if p.PageKind != SummaryPageKind {
			continue
		}
		s := &Source{Name: p.Name, Path: p.path}
		if err := readFrontmatter(p.path, s); err != nil {
			return nil, fmt.Errorf("%s: %w", p.Name, err)
		}
		srcs = append(srcs, s)
	}
	slices.SortFunc(srcs, func(a, b *Source) int { return compareNames(a.Name, b.Name) })
	return srcs, nil
}

var intervalRE = regexp.MustCompile(`^([1-9][0-9]*)([dw])$`)

// ParseInterval returns an interval's length in days, or 0 for "once".
func ParseInterval(s string) (int, error) {
	if s == "once" {
		return 0, nil
	}
	m := intervalRE.FindStringSubmatch(s)
	if m == nil {
		return 0, fmt.Errorf("interval %q isn't \"once\" or a number of days or weeks, like 7d or 4w", s)
	}
	n, err := strconv.Atoi(m[1])
	if m[2] == "w" {
		n *= 7
	}
	return n, err
}

// Due reports whether a pull of everything due should pull s: a source never
// pulled, or a followed source whose interval has passed since its last pull.
func (s *Source) Due(today time.Time) (bool, error) {
	days, err := ParseInterval(s.Interval)
	if err != nil || s.Pulled == "" || days == 0 {
		return err == nil && s.Pulled == "", err
	}
	last, err := time.Parse(dateFormat, s.Pulled)
	if err != nil {
		return false, fmt.Errorf("pulled %q isn't a date", s.Pulled)
	}
	day, _ := time.Parse(dateFormat, today.Format(dateFormat))
	return !day.Before(last.AddDate(0, 0, days)), nil
}

// rawDir is the source's raw folder. A summary page can arrive from a teammate's
// push, so its raw field must name exactly one folder directly under raw/.
func (w *Wiki) rawDir(s *Source) (string, error) {
	slug, ok := strings.CutPrefix(s.Raw, "raw/")
	if !ok || slug == "." || strings.ContainsAny(slug, `/\`) || !filepath.IsLocal(slug) {
		return "", fmt.Errorf("raw %q must be a folder directly under raw/", s.Raw)
	}
	return filepath.Join(w.Root, "raw", slug), nil
}

// Pull runs the source's connector and applies what it returns: changed files
// overwrite raw/<slug>/, files gone upstream are deleted, and the summary page
// gets the new pull record and today's date. If the connector fails, nothing changes.
// A source that needs an approval and has none fails with *UnapprovedError, unrun.
// If it answers with calls for the agent, nothing changes and the error is a *NeedsAgentError.
func (w *Wiki) Pull(s *Source, c connector.Connector, today time.Time) error {
	return w.Deliver(s, c, connector.Delivery{}, today)
}

// NeedsAgentError means a pull can't finish until the agent makes some calls.
type NeedsAgentError struct{ Round connector.Round }

func (e *NeedsAgentError) Error() string { return "the source needs the agent" }

// Pending asks the connector what calls a source needs from the agent, changing
// nothing. It returns nil when a pull needs none.
func (w *Wiki) Pending(s *Source, c connector.Connector) (*connector.Round, error) {
	if ok, err := w.Approved(s); err != nil {
		return nil, err
	} else if !ok {
		return nil, &UnapprovedError{s}
	}
	tmp, err := os.MkdirTemp("", "loremd-pull-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	_, err = ask(s, c, connector.Delivery{}, tmp)
	var needs *NeedsAgentError
	if errors.As(err, &needs) {
		return &needs.Round, nil
	}
	return nil, err
}

// ask runs the source's connector, which writes files into dir, and checks its answer.
func ask(s *Source, c connector.Connector, d connector.Delivery, dir string) (connector.Pull, error) {
	res, err := c.Pull(connector.Request{
		Protocol: connector.Protocol, Message: "pull",
		Target: s.Target, PullRecord: json.RawMessage(s.PullRecord), Dir: dir, Delivery: d,
	})
	if err != nil {
		return res, err
	}
	if len(res.Calls) > 0 {
		return res, &NeedsAgentError{res.Round}
	}
	for _, d := range res.Deleted {
		if !filepath.IsLocal(filepath.FromSlash(d)) {
			return res, fmt.Errorf("connector asked to delete %q, outside the source's raw folder", d)
		}
	}
	files, err := regularFiles(dir)
	if err != nil {
		return res, err
	}
	for _, f := range files {
		b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(f)))
		if err != nil {
			return res, err
		}
		if !utf8.Valid(b) {
			return res, fmt.Errorf("connector wrote %q, which isn't UTF-8 text", f)
		}
	}
	return res, nil
}

// Deliver is Pull with the results of the calls the agent made. The connector may
// answer with another round of calls, which is a *NeedsAgentError again.
func (w *Wiki) Deliver(s *Source, c connector.Connector, d connector.Delivery, today time.Time) error {
	err := w.deliver(s, c, d, today)
	var needs *NeedsAgentError
	var unapproved *UnapprovedError
	if !errors.As(err, &needs) && !errors.As(err, &unapproved) {
		w.markFailed(s, err != nil)
	}
	return err
}

func (w *Wiki) deliver(s *Source, c connector.Connector, d connector.Delivery, today time.Time) error {
	if ok, err := w.Approved(s); err != nil {
		return err
	} else if !ok {
		return &UnapprovedError{s}
	}
	raw, err := w.rawDir(s)
	if err != nil {
		return err
	}
	tmp, err := os.MkdirTemp("", "loremd-pull-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	res, err := ask(s, c, d, tmp)
	if err != nil {
		return err
	}
	// Undo a half-applied pull, so a later commit of other sources doesn't take it.
	if err := applyPull(raw, tmp, res); err != nil {
		return errors.Join(err, w.restore(raw))
	}
	s.Pulled, s.PullRecord = today.Format(dateFormat), string(res.PullRecord)
	kv := []field{{"pulled", s.Pulled}, {"pull_record", s.PullRecord}}
	if s.Index && s.Description == "" {
		if s.Description, err = indexDescription(raw); err != nil {
			return errors.Join(err, w.restore(raw))
		}
		if s.Description != "" {
			kv = append(kv, field{"description", s.Description})
		}
	}
	if err := setFrontmatter(s.Path, kv); err != nil {
		return errors.Join(err, w.restore(raw))
	}
	return nil
}

// maxDescription caps a description taken from an index, in characters.
const maxDescription = 300

// indexDescription is the title and summary of the llms.txt in raw: its "# " heading
// and the quote below it, on one line. It's "" for a file that has neither.
func indexDescription(raw string) (string, error) {
	files, err := regularFiles(raw)
	if err != nil || len(files) == 0 {
		return "", err
	}
	b, err := os.ReadFile(filepath.Join(raw, filepath.FromSlash(files[0])))
	if err != nil {
		return "", err
	}
	var title string
	var summary []string
	for line := range strings.Lines(string(b)) {
		line = strings.TrimSpace(line)
		if quoted, ok := strings.CutPrefix(line, ">"); ok {
			summary = append(summary, strings.Fields(quoted)...)
		} else if heading, ok := strings.CutPrefix(line, "# "); ok && title == "" && summary == nil {
			title = strings.TrimSpace(heading)
		} else if line != "" && (summary != nil || title != "") {
			break
		}
	}
	d := strings.Join(summary, " ")
	if title != "" && d != "" {
		d = title + ": " + d
	} else if d == "" {
		d = title
	}
	if r := []rune(d); len(r) > maxDescription {
		d = string(r[:maxDescription])
	}
	return d, nil
}

// Index is an index source and the files its last pull saved, wiki-relative.
type Index struct {
	*Source
	Files []string
}

// Indexes lists the wiki's index sources.
func (w *Wiki) Indexes() ([]Index, error) {
	srcs, err := w.Sources()
	if err != nil {
		return nil, err
	}
	var indexes []Index
	for _, s := range srcs {
		if !s.Index {
			continue
		}
		files, err := w.rawFiles(s)
		if err != nil {
			return nil, err
		}
		i := Index{Source: s}
		for _, f := range files {
			if f.hash != "" {
				i.Files = append(i.Files, s.Raw+"/"+f.path)
			}
		}
		indexes = append(indexes, i)
	}
	return indexes, nil
}

// applyPull makes raw match a pull's result: files gone upstream are deleted,
// and the files the connector wrote into tmp overwrite raw's.
func applyPull(raw, tmp string, res connector.Pull) error {
	pulled, err := regularFiles(tmp)
	if err != nil {
		return err
	}
	gone := res.Deleted
	if res.Complete {
		have, err := regularFiles(raw)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		for _, f := range have {
			if !slices.Contains(pulled, f) {
				gone = append(gone, f)
			}
		}
	}
	for _, f := range gone {
		if err := os.Remove(filepath.Join(raw, filepath.FromSlash(f))); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	// An empty folder would block a pulled file of the same name.
	if err := removeEmptyFolders(raw); err != nil {
		return err
	}
	for _, f := range pulled {
		b, err := os.ReadFile(filepath.Join(tmp, filepath.FromSlash(f)))
		if err != nil {
			return err
		}
		dst := filepath.Join(raw, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(dst, b, 0o644); err != nil {
			return err
		}
	}
	return nil
}

// removeEmptyFolders removes the folders under dir that hold no files, but not dir itself.
func removeEmptyFolders(dir string) error {
	var folders []string
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() && path != dir {
			folders = append(folders, path)
		}
		return err
	})
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	// The walk lists a folder before what's in it, so go backwards to empty parents last.
	for _, f := range slices.Backward(folders) {
		entries, err := os.ReadDir(f)
		if err != nil {
			return err
		}
		if len(entries) > 0 {
			continue
		}
		if err := os.Remove(f); err != nil {
			return err
		}
	}
	return nil
}

// restore puts a raw folder back as it was at the last commit.
func (w *Wiki) restore(raw string) error {
	rel, err := filepath.Rel(w.Root, raw)
	if err != nil {
		return err
	}
	// -x removes ignored files too: the pull may have written some.
	if _, err := w.git("clean", "-fdqx", "--", rel); err != nil {
		return err
	}
	// A source never committed yet has nothing at HEAD to check out.
	if at, err := w.git("ls-tree", "HEAD", "--", filepath.ToSlash(rel)); err != nil || at == "" {
		return err
	}
	_, err = w.git("checkout", "-q", "HEAD", "--", rel)
	return err
}

// regularFiles lists the regular files under dir as slash-separated relative paths.
// Symlinks are skipped so nothing outside dir is followed.
func regularFiles(dir string) ([]string, error) {
	var files []string
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return err
		}
		rel, err := filepath.Rel(dir, path)
		files = append(files, filepath.ToSlash(rel))
		return err
	})
	return files, err
}

type field struct {
	key string
	val any
}

// setFrontmatter sets keys in a page's frontmatter, keeping every other key,
// its order and style, and the body byte for byte.
func setFrontmatter(path string, kv []field) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	lines := strings.Split(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n")
	end := slices.Index(lines[1:], "---")
	if lines[0] != "---" || end < 0 {
		return fmt.Errorf("%s has no frontmatter", path)
	}
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(strings.Join(lines[1:1+end], "\n")), &doc); err != nil {
		return fmt.Errorf("%s: frontmatter: %w", path, err)
	}
	if len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		return fmt.Errorf("%s: frontmatter isn't a mapping", path)
	}
	m := doc.Content[0]
	for _, p := range kv {
		// A string stays a plain scalar so a date isn't quoted; other values encode by type.
		val := &yaml.Node{Kind: yaml.ScalarNode}
		if str, ok := p.val.(string); ok {
			val.Value = str
		} else if err := val.Encode(p.val); err != nil {
			return err
		}
		if i := slices.IndexFunc(m.Content, func(n *yaml.Node) bool { return n.Value == p.key }); i >= 0 && i%2 == 0 {
			m.Content[i+1] = val
		} else {
			m.Content = append(m.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: p.key}, val)
		}
	}
	var out bytes.Buffer
	enc := yaml.NewEncoder(&out)
	enc.SetIndent(2)
	if err := enc.Encode(m); err != nil {
		return err
	}
	body := strings.Join(lines[2+end:], "\n")
	return os.WriteFile(path, []byte("---\n"+out.String()+"---\n"+body), 0o644)
}

// bannedNameChars can't be in a page name: they break a filename or a link.
const bannedNameChars = `/\:[]#^|<>?`

// ValidName checks a page's name or title works as a filename and inside a link.
func ValidName(name string) error {
	if strings.TrimSpace(name) == "" || strings.HasPrefix(name, ".") || strings.ContainsAny(name, bannedNameChars) {
		return fmt.Errorf("%q can't be a page name: it must be non-empty, not start with a dot, and not contain / \\ : [ ] # ^ | < > ?", name)
	}
	return nil
}

// AsName turns s into a valid page name, or "" if nothing is left: the
// characters a page name can't hold become spaces, and leading dots go.
func AsName(s string) string {
	words := strings.FieldsFunc(s, func(r rune) bool { return unicode.IsSpace(r) || strings.ContainsRune(bannedNameChars, r) })
	return strings.TrimLeft(strings.Join(words, " "), ". ")
}

// Slug turns a page name into its raw folder name: lowercase letters and digits joined by dashes.
func Slug(name string) string {
	f := strings.FieldsFunc(strings.ToLower(name), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	return strings.Join(f, "-")
}

// NameTaken reports whether a new page can't be named name, its kind's abbreviation
// included: a page has it, ignoring case, or its raw folder already exists.
func (w *Wiki) NameTaken(name string) (bool, error) {
	pages, err := w.pages()
	if err != nil {
		return false, err
	}
	if slices.ContainsFunc(pages, func(p page) bool { return strings.EqualFold(p.Name, name) }) {
		return true, nil
	}
	slug := Slug(name)
	if slug == "" {
		return true, nil
	}
	_, err = os.Stat(filepath.Join(w.Root, "raw", slug))
	return err == nil, nil
}

// AddSource writes s's summary page, titled title, in pages/, with an empty ingest
// state and a raw folder named after the page. It doesn't pull.
func (w *Wiki) AddSource(title string, s *Source) error {
	if err := ValidName(title); err != nil {
		return err
	}
	name := w.PageName(SummaryPageKind, title)
	taken, err := w.NameTaken(name)
	if err != nil {
		return err
	}
	if taken {
		return fmt.Errorf("the name %q is taken; pass another --name", name)
	}
	if _, err := ParseInterval(s.Interval); err != nil {
		return err
	}
	s.Name, s.PageKind, s.Raw, s.Ingested = name, SummaryPageKind, "raw/"+Slug(name), map[string]string{}
	s.Path = filepath.Join(w.Root, PagesDir, name+".md")
	return writePage(s.Path, s, "# "+title)
}

// Edit sets a source's interval and target, unless they're empty, and its
// proposed mark, unless nil. Marking a proposed source shipped clears its ingest
// state, so every file is pending again (architecture decision 10).
func (s *Source) Edit(interval, target string, proposed *bool) error {
	var kv []field
	if interval != "" {
		if _, err := ParseInterval(interval); err != nil {
			return err
		}
		s.Interval = interval
		kv = append(kv, field{"interval", interval})
	}
	if target != "" {
		s.Target = target
		// The record describes the old target, so a connector could take the new one for unchanged.
		s.PullRecord = ""
		kv = append(kv, field{"target", target}, field{"pull_record", ""})
	}
	if proposed != nil {
		if s.Proposed && !*proposed {
			s.Ingested = map[string]string{}
			kv = append(kv, field{"ingested", s.Ingested})
		}
		s.Proposed = *proposed
		kv = append(kv, field{"proposed", *proposed})
	}
	return setFrontmatter(s.Path, kv)
}

// RemoveSource deletes s's summary page and raw folder.
func (w *Wiki) RemoveSource(s *Source) error {
	raw, err := w.rawDir(s)
	if err != nil {
		return err
	}
	return errors.Join(os.Remove(s.Path), os.RemoveAll(raw))
}
