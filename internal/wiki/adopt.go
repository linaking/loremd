package wiki

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"
)

// Adopted reports whether s has no connector: ingest adopted it from a file or
// folder dropped into raw/, so there's nothing to pull.
func (s *Source) Adopted() bool { return s.SourceKind == "" }

// dotRaw reports whether a wiki-relative path is a dotfile, or inside a dot folder, under raw/.
func dotRaw(path string) bool {
	rest, ok := strings.CutPrefix(path, "raw/")
	return ok && (strings.HasPrefix(rest, ".") || strings.Contains(rest, "/."))
}

// untracked lists the files under raw/ git neither tracks nor ignores.
func (w *Wiki) untracked() ([]string, error) {
	out, err := w.git("ls-files", "-z", "--others", "--exclude-standard", "--", "raw")
	if err != nil || out == "" {
		return nil, err
	}
	return strings.Split(strings.TrimSuffix(out, "\x00"), "\x00"), nil
}

// Dropped lists the sources Adopt would create, one for each new top-level entry
// of raw/ that no source owns. It changes nothing, and fails if any can't be adopted.
func (w *Wiki) Dropped() ([]*Source, error) {
	paths, err := w.untracked()
	if err != nil || len(paths) == 0 {
		return nil, err
	}
	out, err := w.git("ls-files", "-z", "--", "raw")
	if err != nil {
		return nil, err
	}
	owned := map[string]bool{} // top-level entries of raw/, lowercased
	top := func(path string) string {
		entry, _, _ := strings.Cut(strings.TrimPrefix(path, "raw/"), "/")
		return entry
	}
	for _, f := range strings.Split(out, "\x00") {
		owned[strings.ToLower(top(f))] = true
	}
	srcs, err := w.Sources()
	if err != nil {
		return nil, err
	}
	for _, s := range srcs {
		owned[strings.ToLower(top(s.Raw))] = true
	}

	var dropped []*Source
	byEntry, bySlug := map[string]*Source{}, map[string]string{}
	for _, path := range paths {
		entry := top(path)
		if dotRaw(path) || owned[strings.ToLower(entry)] {
			continue
		}
		info, err := os.Lstat(filepath.Join(w.Root, filepath.FromSlash(path)))
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("%q isn't a regular file (a symlink or a git repo, say); remove it from raw/", path)
		}
		b, err := os.ReadFile(filepath.Join(w.Root, filepath.FromSlash(path)))
		if err != nil {
			return nil, err
		}
		if !utf8.Valid(b) {
			return nil, fmt.Errorf("%q isn't UTF-8 text; remove it from raw/", path)
		}
		s := byEntry[entry]
		if s == nil {
			title := entry
			if path == "raw/"+entry { // a loose file
				title = strings.TrimSuffix(entry, filepath.Ext(entry))
			}
			if err := ValidName(title); err != nil {
				return nil, fmt.Errorf("rename raw/%s: %w", entry, err)
			}
			name := w.PageName(SummaryPageKind, title)
			taken, err := w.NameTaken(name)
			if err != nil {
				return nil, err
			}
			if _, twice := bySlug[Slug(name)]; taken || twice {
				return nil, fmt.Errorf("rename %q: the name %q is taken", "raw/"+entry, name)
			}
			s = &Source{Name: name, Path: filepath.Join(w.Root, PagesDir, name+".md"), PageKind: SummaryPageKind,
				Raw: "raw/" + Slug(name), Ingested: map[string]string{}, dropped: map[string]string{}}
			byEntry[entry], bySlug[Slug(name)] = s, name
			dropped = append(dropped, s)
		}
		rel := entry
		if path != "raw/"+entry {
			rel = strings.TrimPrefix(path, "raw/"+entry+"/")
		}
		s.dropped[rel] = path
	}
	return dropped, nil
}

// Adopt moves each dropped entry into a source's raw folder, writes its summary
// page and commits them. It returns the new sources. A failure, or any other
// change under raw/, leaves raw/ as it was. The caller holds the lock.
func (w *Wiki) Adopt() (_ []*Source, err error) {
	dropped, err := w.Dropped()
	if err != nil {
		return nil, err
	}
	var from []string
	for _, s := range dropped {
		for _, path := range s.dropped {
			from = append(from, path)
		}
	}
	if err := w.checkRaw(from); err != nil || len(dropped) == 0 {
		return nil, err
	}

	var moved [][2]string
	var pages, names []string
	defer func() {
		if err == nil {
			return
		}
		// Unstage first: the commit may have failed with everything added.
		staged := []string{"reset", "-q", "--", "index.md", "log.md"}
		for _, s := range dropped {
			staged = append(staged, s.Raw, PagesDir+"/"+s.Name+".md")
		}
		_, resetErr := w.git(staged...)
		err = errors.Join(err, resetErr)
		for _, m := range slices.Backward(moved) {
			err = errors.Join(err, os.MkdirAll(filepath.Dir(m[0]), 0o755), os.Rename(m[1], m[0]))
		}
		for _, p := range pages {
			err = errors.Join(err, os.Remove(p))
		}
		err = errors.Join(err, removeEmptyFolders(filepath.Join(w.Root, "raw")), w.RebuildIndex())
	}()
	for _, s := range dropped {
		for rel, path := range s.dropped {
			old := filepath.Join(w.Root, filepath.FromSlash(path))
			dst := filepath.Join(w.Root, filepath.FromSlash(s.Raw), filepath.FromSlash(rel))
			if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
				return nil, err
			}
			if err := os.Rename(old, dst); err != nil {
				return nil, err
			}
			moved = append(moved, [2]string{old, dst})
		}
		if err := writePage(s.Path, s, "# "+w.title(s.Name)); err != nil {
			return nil, err
		}
		pages = append(pages, s.Path)
		names = append(names, s.Name)
	}
	// Drop the folders the moves emptied. One holding a skipped file stays.
	if err := removeEmptyFolders(filepath.Join(w.Root, "raw")); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	if _, _, err := w.Commit("add", strings.Join(names, ", "), dropped...); err != nil {
		return nil, err
	}
	return dropped, nil
}
