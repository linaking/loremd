package wiki

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// quoted makes setFrontmatter quote a string as YAML needs, which a wikilink does.
type quoted string

// PageNames lists every page's name.
func (w *Wiki) PageNames() ([]string, error) {
	pages, err := w.pages()
	if err != nil {
		return nil, err
	}
	names := make([]string, len(pages))
	for i, p := range pages {
		names[i] = p.Name
	}
	slices.SortFunc(names, compareNames)
	return names, nil
}

// CheckClean fails if the wiki has uncommitted changes.
func (w *Wiki) CheckClean() error {
	status, err := w.git("status", "--porcelain", "--untracked-files=all")
	if err == nil && status != "" {
		err = errors.New("the wiki has uncommitted changes; run loremd commit first")
	}
	return err
}

// Rename retitles the page named old (ignoring case), updates every reference to
// it and commits once. A failure leaves the wiki as it was. It returns the old
// name as the page had it, and the new one. The caller holds the lock.
func (w *Wiki) Rename(old, title string) (_, _ string, err error) {
	// Commit takes the whole tree, and HEAD is what a failed rename goes back to.
	if err := w.CheckClean(); err != nil {
		return "", "", err
	}
	pages, err := w.pages()
	if err != nil {
		return "", "", err
	}
	var found []page
	for _, p := range pages {
		if strings.EqualFold(p.Name, old) {
			found = append(found, p)
		}
	}
	if len(found) != 1 {
		return "", "", fmt.Errorf("%d pages are named %q; want exactly one", len(found), old)
	}
	pg := found[0]
	old = pg.Name
	if w.Config.abbreviation(pg.PageKind) == "" {
		return "", "", fmt.Errorf("%s has no page kind the schema knows, so it can't be renamed", old)
	}
	if err := ValidName(title); err != nil {
		return "", "", err
	}
	name := w.PageName(pg.PageKind, title)
	if name == old {
		return "", "", fmt.Errorf("the page is already named %q", name)
	}
	taken := fmt.Errorf("the name %q is taken", name)

	// The raw folder moves only for a summary page that names one.
	var src *Source
	var oldRaw, newRaw string
	slug := Slug(name)
	if slug == "" {
		return "", "", taken
	}
	srcs, err := w.Sources()
	if err != nil {
		return "", "", err
	}
	if i := slices.IndexFunc(srcs, func(s *Source) bool { return s.Path == pg.path }); i >= 0 && srcs[i].Raw != "" {
		src = srcs[i]
		if oldRaw, err = w.rawDir(src); err != nil {
			return "", "", err
		}
		newRaw = filepath.Join(w.Root, "raw", slug)
	}
	for _, p := range pages {
		if p.path != pg.path && strings.EqualFold(p.Name, name) {
			return "", "", taken
		}
	}
	// The page's own raw folder doesn't count: a change of case or punctuation keeps it.
	ownSlug := slug == Slug(old)
	if src != nil {
		ownSlug = src.Raw == "raw/"+slug
		for _, s := range srcs {
			if s != src && (s.Raw == "raw/"+slug || s.Raw == src.Raw) {
				return "", "", fmt.Errorf("%s shares the raw folder %s", s.Name, s.Raw)
			}
		}
	}
	if !ownSlug {
		if _, err := os.Lstat(filepath.Join(w.Root, "raw", slug)); !errors.Is(err, fs.ErrNotExist) {
			return "", "", taken
		}
	}

	// Work out every change before writing any.
	uncited, err := w.readUncited()
	if err != nil {
		return "", "", err
	}
	r := renaming{old: old, name: name, oldTitle: w.title(old), title: title}
	if src != nil {
		r.oldRaw, r.raw = src.Raw, "raw/"+slug
	}
	before, after := map[string][]byte{}, map[string]string{} // by path
	front := map[string][]field{}                             // frontmatter values holding a link
	var rekeyed []string
	rekey := false
	for _, p := range pages {
		b, err := os.ReadFile(p.path)
		if err != nil {
			return "", "", err
		}
		lines := strings.Split(string(b), "\n")
		start := 0
		if strings.TrimSuffix(lines[0], "\r") == "---" {
			start = 2 + slices.IndexFunc(lines[1:], func(l string) bool { return strings.TrimSuffix(l, "\r") == "---" })
		}
		renamed := r.body(lines, start, p.path == pg.path)
		parent, _ := p.Parent.(string)
		for _, f := range [][2]string{{"parent", parent}, {"description", p.Description}} {
			if n := r.links(f[1]); n != f[1] {
				front[p.path] = append(front[p.path], field{f[0], quoted(n)})
			}
		}
		if out := strings.Join(renamed, "\n"); out != string(b) || front[p.path] != nil {
			before[p.path], after[p.path] = b, out
		}

		// An entry in uncited.txt is a hash of the claim's text and its page's name.
		newName := p.Name
		if p.path == pg.path {
			newName = name
		}
		was, is := parse(noCR(lines), start).blocks, parse(noCR(renamed), start).blocks
		for i, bl := range was {
			k := uncitedKey(p.Name, bl.text)
			if uncited[k] == 0 {
				continue
			}
			uncited[k]--
			n := uncitedKey(newName, is[i].text)
			rekeyed = append(rekeyed, n)
			rekey = rekey || n != k
		}
	}
	for k, n := range uncited { // entries that match no claim stay as they are
		for range n {
			rekeyed = append(rekeyed, k)
		}
	}
	for _, f := range []string{"index.md", "log.md", UncitedFile} {
		path := filepath.Join(w.Root, f)
		b, err := os.ReadFile(path)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return "", "", err
		}
		before[path] = b
	}

	// Write, undoing all of it on a failure. Files are put back from memory and
	// folders moved back, not checked out from HEAD, so ignored raw files survive.
	newPath := filepath.Join(filepath.Dir(pg.path), name+".md")
	var moved [][2]string
	move := func(from, to string) error {
		if err := os.Rename(from, to); err != nil {
			return err
		}
		moved = append(moved, [2]string{from, to})
		return nil
	}
	defer func() {
		if err == nil {
			return
		}
		for _, m := range slices.Backward(moved) {
			err = errors.Join(err, os.Rename(m[1], m[0]))
		}
		for path, b := range before {
			err = errors.Join(err, os.WriteFile(path, b, 0o644))
		}
		_, resetErr := w.git("reset", "-q") // the tree was clean, so the index was HEAD's
		err = errors.Join(err, resetErr)
	}()
	for path, content := range after {
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			return "", "", err
		}
		if f := front[path]; f != nil {
			if err := setFrontmatter(path, f); err != nil {
				return "", "", err
			}
		}
	}
	if rekey {
		if err := w.writeUncited(rekeyed, 0); err != nil {
			return "", "", err
		}
	}
	rel, err := filepath.Rel(w.Root, pg.path)
	if err != nil {
		return "", "", err
	}
	// Forget the old path, or git misses a change of case on a filesystem that ignores it.
	if _, err := w.git("rm", "--cached", "-q", "--ignore-unmatch", "--", rel); err != nil {
		return "", "", err
	}
	if err := move(pg.path, newPath); err != nil {
		return "", "", err
	}
	var pulled []*Source
	if src != nil {
		if oldRaw != newRaw {
			if _, err := os.Lstat(oldRaw); err == nil {
				if err := move(oldRaw, newRaw); err != nil {
					return "", "", err
				}
			}
		}
		if err := setFrontmatter(newPath, []field{{"raw", r.raw}}); err != nil {
			return "", "", err
		}
		src.Path, src.Raw = newPath, r.raw
		pulled = append(pulled, src) // keeps ignored raw files tracked
	}
	if _, _, err := w.Commit("rename", old+" to "+name, pulled...); err != nil {
		return "", "", err
	}
	return old, name, nil
}

func noCR(lines []string) []string {
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = strings.TrimSuffix(l, "\r")
	}
	return out
}

// renaming is one page's change of name. oldRaw and raw are "" unless it has a raw folder.
type renaming struct {
	old, name, oldTitle, title, oldRaw, raw string
}

// body returns lines with the body's references renamed, leaving code alone.
// own is set for the renamed page, whose title heading changes too.
func (r renaming) body(lines []string, start int, own bool) []string {
	out := slices.Clone(lines)
	var fence string
	var inFootnote bool
	for i := start; i < len(out); i++ {
		line := strings.TrimSuffix(out[i], "\r")
		cr := out[i][len(line):]
		trimmed := strings.TrimSpace(line)
		if fence != "" {
			if strings.HasPrefix(trimmed, fence) {
				fence = ""
			}
			continue
		}
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			fence, inFootnote = trimmed[:3], false
			continue
		}
		inFootnote = footDefRE.MatchString(line) || inFootnote && trimmed != "" && (line[0] == ' ' || line[0] == '\t')
		if own && line == "# "+r.oldTitle {
			line, own = "# "+r.title, false
		}
		line = r.links(line)
		if inFootnote && r.oldRaw != "" {
			line = replaceOutsideCode(line, regexp.MustCompile(`(^|[\s,])`+regexp.QuoteMeta(r.oldRaw+"/")), func(m string) string {
				return strings.TrimSuffix(m, r.oldRaw+"/") + r.raw + "/"
			})
		}
		out[i] = line + cr
	}
	return out
}

// links renames the wikilinks in s that name the old page. Text that shows the
// old title shows the new one; other wording is kept.
func (r renaming) links(s string) string {
	return replaceOutsideCode(s, wikilinkRE, func(link string) string {
		m := wikilinkRE.FindStringSubmatch(link)
		target := linkTarget(m[2])
		ext := filepath.Ext(target)
		if !strings.EqualFold(target, r.old) || m[1] == "!" && ext != "" && ext != ".md" {
			return link
		}
		dest, text, piped := strings.Cut(m[2], "|")
		dest, anchor, anchored := strings.Cut(dest, "#")
		i := strings.LastIndex(dest, target)
		dest = dest[:i] + r.name + dest[i+len(target):]
		if anchored {
			dest += "#" + anchor
		}
		if piped {
			if text == r.oldTitle {
				text = r.title
			}
			dest += "|" + text
		}
		return m[1] + "[[" + dest + "]]"
	})
}

// replaceOutsideCode replaces re's matches in line that don't start inside a code span.
func replaceOutsideCode(line string, re *regexp.Regexp, repl func(string) string) string {
	code := codeSpanRE.FindAllStringIndex(line, -1)
	var b strings.Builder
	end := 0
	for _, m := range re.FindAllStringIndex(line, -1) {
		if slices.ContainsFunc(code, func(c []int) bool { return m[0] >= c[0] && m[0] < c[1] }) {
			continue
		}
		b.WriteString(line[end:m[0]])
		b.WriteString(repl(line[m[0]:m[1]]))
		end = m[1]
	}
	return b.String() + line[end:]
}
