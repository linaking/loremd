package wiki

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"
)

// Limits a loremd.toml that doesn't set them gets (architecture decision 17).
const (
	defaultBatchBytes = 150_000
	defaultSplitBytes = 500_000
)

// Batch is what one ingest session covers of one source, as the lockfile records it.
type Batch struct {
	Source string   `toml:"source"`
	Files  []string `toml:"files"` // a part of a split file is written "big.md#2/5"
	// Ingested is the source's whole ingest state once the session commits. Writing
	// all of it undoes any change the agent made to the map.
	Ingested map[string]string `toml:"ingested"`
}

// Item is one raw file, or one part of a split one, handed to the agent.
type Item struct {
	Source      *Source
	Path        string // wiki-relative: raw/sum-rfc-12/rfc-12.md
	Status      string // new, changed or deleted
	Part, Parts int    // 0 unless the file is split
	Line, End   int    // the lines to read, 1-based and inclusive; 0 for a deleted file
	Size        int64  // the bytes to read, of the part for a split file
}

// rawFile is a raw file and how it stands against its source's ingest state.
type rawFile struct {
	path  string // relative to the source's raw folder
	hash  string // "" when it was deleted upstream
	state string // its entry in the ingested map, "" for none
	size  int64
	lines int
	at    string // wiki-relative, where its content lies now
}

func (f rawFile) pending() bool { return f.hash == "" || f.state != f.hash }

// rawFiles lists a source's raw files by path, with those deleted since they were ingested.
// Only files git tracks count, since a pull commits all it writes: a stray ignored
// file, like .DS_Store, isn't a raw source.
func (w *Wiki) rawFiles(s *Source) ([]rawFile, error) {
	if s.Raw == "" {
		return nil, nil // a summary page written by hand, with nothing to pull
	}
	if s.dropped != nil {
		var files []rawFile
		for _, name := range slices.Sorted(maps.Keys(s.dropped)) {
			f, err := w.readRaw(name, s.dropped[name], "")
			if err != nil {
				return nil, err
			}
			files = append(files, f)
		}
		return files, nil
	}
	dir, err := w.rawDir(s)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", s.Name, err)
	}
	out, err := w.git("ls-files", "-z", "--", s.Raw)
	if err != nil {
		return nil, err
	}
	tracked := map[string]bool{}
	for _, f := range strings.Split(out, "\x00") {
		tracked[strings.TrimPrefix(f, s.Raw+"/")] = true
	}
	names, err := regularFiles(dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	gone := maps.Clone(s.Ingested)
	var files []rawFile
	for _, name := range names {
		if !tracked[name] {
			continue
		}
		f, err := w.readRaw(name, s.Raw+"/"+name, s.Ingested[name])
		if err != nil {
			return nil, err
		}
		files = append(files, f)
		delete(gone, name)
	}
	for name, state := range gone {
		files = append(files, rawFile{path: name, state: state})
	}
	slices.SortFunc(files, func(a, b rawFile) int { return strings.Compare(a.path, b.path) })
	return files, nil
}

func (w *Wiki) readRaw(name, at, state string) (rawFile, error) {
	b, err := os.ReadFile(filepath.Join(w.Root, filepath.FromSlash(at)))
	if err != nil {
		return rawFile{}, err
	}
	sum := sha256.Sum256(b)
	return rawFile{
		path: name, hash: hex.EncodeToString(sum[:])[:12], state: state, at: at,
		size: int64(len(b)), lines: len(bytes.Split(bytes.TrimSuffix(b, []byte("\n")), []byte("\n"))),
	}, nil
}

// PlannedBatch is what one ingest session covers. Batches holds its files by source.
type PlannedBatch struct {
	Items   []Item
	Batches []Batch
}

// NextBatch is the first batch Plan lists, or an empty one when nothing is pending.
func (w *Wiki) NextBatch(from string) (PlannedBatch, error) {
	plan, err := w.Plan(from)
	if err != nil || len(plan) == 0 {
		return PlannedBatch{}, err
	}
	return plan[0], nil
}

// Plan lists the batches successive ingest sessions would open: pending files by
// summary page name, then path, each batch up to the budget. A file over the budget
// runs alone, and one over the split threshold runs one part at a time. A batch stops
// at the first file that doesn't fit, so the order never depends on sizes.
// from starts the plan at "<source>" or "<source>:<raw path>" instead of the front.
func (w *Wiki) Plan(from string) ([]PlannedBatch, error) {
	budget, split := w.Config.Limits.BatchBytes, w.Config.Limits.SplitBytes
	if budget <= 0 {
		budget = defaultBatchBytes
	}
	if split <= 0 {
		split = defaultSplitBytes
	}
	srcs, err := w.Sources()
	if err != nil {
		return nil, err
	}
	// Dropped files are planned under the sources Adopt will give them.
	dropped, err := w.Dropped()
	if err != nil {
		return nil, err
	}
	srcs = append(srcs, dropped...)
	slices.SortFunc(srcs, func(a, b *Source) int { return compareNames(a.Name, b.Name) })
	name, path, hasPath := strings.Cut(from, ":") // a source name has no ':'
	if from != "" {
		i := slices.IndexFunc(srcs, func(s *Source) bool { return strings.EqualFold(s.Name, name) })
		if i < 0 {
			return nil, fmt.Errorf("no source named %q", name)
		}
		if srcs = srcs[i:]; srcs[0].Index {
			return nil, fmt.Errorf("%s is an index, which is never ingested", srcs[0].Name)
		}
	}
	type queued struct {
		s *Source
		f rawFile
	}
	var queue []queued
	for i, s := range srcs {
		if s.Index {
			continue // its links never become pages or claims
		}
		files, err := w.rawFiles(s)
		if err != nil {
			return nil, err
		}
		if i == 0 && hasPath {
			at := slices.IndexFunc(files, func(f rawFile) bool { return f.path == path })
			if at < 0 {
				return nil, fmt.Errorf("%s has no raw file %q", s.Name, path)
			}
			if !files[at].pending() {
				return nil, fmt.Errorf("%s in %s isn't pending", path, s.Name)
			}
			files = files[at:]
		}
		for _, f := range files {
			if f.pending() {
				queue = append(queue, queued{s, f})
			}
		}
		if i == 0 && from != "" && len(queue) == 0 {
			return nil, fmt.Errorf("%s has nothing pending", s.Name)
		}
	}
	var plan []PlannedBatch
	for len(queue) > 0 {
		var next PlannedBatch
		var total int64
		for len(queue) > 0 {
			s, f := queue[0].s, queue[0].f
			alone := f.size > budget || f.size > split
			if len(next.Items) > 0 && (alone || total+f.size > budget) {
				break
			}
			it := Item{Source: s, Path: s.Raw + "/" + f.path, Status: "changed", Line: 1, End: f.lines, Size: f.size}
			label, state := f.path, f.hash
			switch {
			case f.hash == "":
				it.Status, it.Line = "deleted", 0
			case f.state == "":
				it.Status = "new"
			}
			if f.size > split {
				content, err := os.ReadFile(filepath.Join(w.Root, filepath.FromSlash(f.at)))
				if err != nil {
					return nil, err
				}
				parts := splitAtHeadings(string(content), int(split))
				it.Part, it.Parts = nextPart(f, len(parts)), len(parts)
				// A part cut inside a long line shares that line with the next part.
				it.Line += strings.Count(strings.Join(parts[:it.Part-1], ""), "\n")
				it.End = it.Line + strings.Count(strings.TrimSuffix(parts[it.Part-1], "\n"), "\n")
				it.Size = int64(len(parts[it.Part-1]))
				progress := fmt.Sprintf("#%d/%d", it.Part, it.Parts)
				label += progress
				if it.Part < it.Parts {
					state += progress
				}
			}
			if n := len(next.Batches); n == 0 || next.Batches[n-1].Source != s.Name {
				// Carries what earlier batches of the plan leave ingested.
				s.Ingested = maps.Clone(s.Ingested)
				if s.Ingested == nil {
					s.Ingested = map[string]string{}
				}
				next.Batches = append(next.Batches, Batch{Source: s.Name, Ingested: s.Ingested})
			}
			b := &next.Batches[len(next.Batches)-1]
			next.Items = append(next.Items, it)
			b.Files = append(b.Files, label)
			if f.hash == "" {
				delete(b.Ingested, f.path)
			} else {
				b.Ingested[f.path] = state
			}
			total += f.size
			if state != f.hash {
				queue[0].f.state = state // its next part is still pending
			} else {
				queue = queue[1:]
			}
			if alone {
				break
			}
		}
		plan = append(plan, next)
	}
	return plan, nil
}

// nextPart is the 1-based part to ingest next. It starts over when the content or the
// number of parts changed.
// shortcut: a changed split_bytes that gives the same number of parts goes unnoticed; record the threshold if that bites.
func nextPart(f rawFile, parts int) int {
	for done := 1; done < parts; done++ {
		if f.state == fmt.Sprintf("%s#%d/%d", f.hash, done, parts) {
			return done + 1
		}
	}
	return 1
}

// splitAtHeadings cuts text into parts of at most limit bytes, each ending just before the
// last heading that fits. Where no heading fits it cuts at a line, and in a longer
// line at a character.
func splitAtHeadings(text string, limit int) []string {
	var headings []int
	fence, at := "", 0
	for line := range strings.Lines(text) {
		trimmed := strings.TrimSpace(line)
		switch {
		case fence != "":
			if strings.HasPrefix(trimmed, fence) {
				fence = ""
			}
		case strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~"):
			fence = trimmed[:3]
		case headingRE.MatchString(strings.TrimRight(line, "\r\n")):
			headings = append(headings, at)
		}
		at += len(line)
	}
	var parts []string
	start := 0
	for len(text)-start > limit {
		end := start
		for _, h := range headings {
			if h > start && h <= start+limit {
				end = h
			}
		}
		if end == start {
			end = start + strings.LastIndexByte(text[start:start+limit], '\n') + 1
		}
		if end == start {
			for end = start + limit; end > start && !utf8.RuneStart(text[end]); end-- {
			}
		}
		if end == start { // a limit smaller than one character
			_, n := utf8.DecodeRuneInString(text[start:])
			end = start + n
		}
		parts = append(parts, text[start:end])
		start = end
	}
	if start < len(text) {
		parts = append(parts, text[start:])
	}
	return parts
}

// MarkIngested writes the ingest state a session's batch leaves on its summary
// pages. undo puts the pages back, for a session that then fails to commit.
func (w *Wiki) MarkIngested(batches []Batch) (undo func() error, err error) {
	old := map[string][]byte{}
	undo = func() error {
		var errs error
		for path, b := range old {
			errs = errors.Join(errs, os.WriteFile(path, b, 0o644))
		}
		return errs
	}
	srcs, err := w.Sources()
	if err != nil {
		return undo, err
	}
	for _, b := range batches {
		i := slices.IndexFunc(srcs, func(s *Source) bool { return s.Name == b.Source })
		if i < 0 {
			return undo, fmt.Errorf("the session's source %q has no summary page any more; restore the page, with its frontmatter", b.Source)
		}
		page, err := os.ReadFile(srcs[i].Path)
		if err != nil {
			return undo, err
		}
		old[srcs[i].Path] = page
		if err := setFrontmatter(srcs[i].Path, []field{{"ingested", b.Ingested}}); err != nil {
			return undo, err
		}
	}
	return undo, nil
}

// CheckRaw fails if anything under raw/ differs from the last commit. A pull or
// an adoption commits what it writes, so such a change came from somewhere else.
func (w *Wiki) CheckRaw() error { return w.checkRaw(nil) }

// checkRaw is CheckRaw, allowing the paths in except.
func (w *Wiki) checkRaw(except []string) error {
	status, err := w.status("raw")
	if err != nil || status == "" {
		return err
	}
	var paths []string
	for _, entry := range strings.Split(strings.TrimSuffix(status, "\x00"), "\x00") {
		if path := entry[min(3, len(entry)):]; !slices.Contains(except, path) {
			paths = append(paths, fmt.Sprintf("  %q", path))
		}
	}
	if len(paths) == 0 {
		return nil
	}
	return fmt.Errorf("raw sources changed without a pull; restore them with git, or run loremd pull <source> again if a pull was interrupted. A new file or folder put in raw/ is added by loremd ingest:\n%s", strings.Join(paths, "\n"))
}

// rawCitation checks the raw file and line a footnote cites in s. It returns
// what's wrong, or "". A pending file is never wrong: its pages catch up when it's ingested.
func rawCitation(s *Source, files []rawFile, path string, line int) string {
	name, ok := strings.CutPrefix(path, s.Raw+"/")
	if s.Raw == "" || !ok {
		return fmt.Sprintf("%s isn't in the raw folder of [[%s]]", path, s.Name)
	}
	i, found := slices.BinarySearchFunc(files, name, func(f rawFile, name string) int { return cmp.Compare(f.path, name) })
	switch {
	case !found:
		return path + " doesn't exist"
	case !files[i].pending() && line > files[i].lines:
		return fmt.Sprintf("%s has only %d line(s), not %d", path, files[i].lines, line)
	}
	return ""
}
