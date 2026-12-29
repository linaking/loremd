package connector

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"
)

// File is the built-in file connector. Its target is the path of a local file or
// folder, or a glob with * ? [..] ** and {a,b}, where ** matches any number of folders. The path is absolute
// or starts with ~/, so it means the same from any directory.
//
// It copies UTF-8 files; anything else is skipped. Inside a folder or glob it also
// skips symlinks, which could lead outside what was approved, and hidden files
// unless the glob names them with a dot, as a shell does.
type File struct{}

func (File) Describe() (Description, error) {
	return Description{Protocol: Protocol, SourceKind: "file", Summary: "A local file, folder or glob (with ** and {a,b}): an absolute path, or one starting with ~/"}, nil
}

// ApprovalText is the path or glob with ~ expanded.
func (File) ApprovalText(target string) (string, error) { return localPath(target) }

// localPath expands ~ and requires an absolute path.
func localPath(target string) (string, error) {
	p := target
	if p == "~" || strings.HasPrefix(p, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		p = home + p[1:]
	}
	if !filepath.IsAbs(p) {
		return "", fmt.Errorf("%q must be an absolute path or start with ~/", target)
	}
	return filepath.Clean(p), nil
}

func (f File) Preview(req Request) (Preview, error) {
	base, files, err := f.files(req.Target)
	if err != nil {
		return Preview{}, err
	}
	title := filepath.Base(base)
	if p, err := f.ApprovalText(req.Target); err == nil && len(files) == 1 && filepath.Join(base, files[0]) == p {
		title = strings.TrimSuffix(files[0], filepath.Ext(files[0]))
		if title == "" { // a dotfile, such as .zshrc
			title = files[0]
		}
	}
	return Preview{Title: strings.Trim(title, "./"), Files: files}, nil
}

func (f File) Pull(req Request) (Pull, error) {
	base, files, err := f.files(req.Target)
	if err != nil {
		return Pull{}, err
	}
	for _, name := range files {
		b, err := os.ReadFile(filepath.Join(base, filepath.FromSlash(name)))
		if err != nil {
			return Pull{}, err
		}
		dst := filepath.Join(req.Dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return Pull{}, err
		}
		if err := os.WriteFile(dst, b, 0o644); err != nil {
			return Pull{}, err
		}
	}
	return Pull{Complete: true, PullRecord: noRecord}, nil
}

// files lists the target's UTF-8 files relative to base: the folder itself, a
// file's folder, or the part of a glob before its first wildcard. Matching nothing
// is an error, so an unmounted folder never empties the source's raw folder.
func (f File) files(target string) (base string, files []string, err error) {
	p, err := f.ApprovalText(target)
	if err != nil {
		return "", nil, err
	}
	var found []string
	info, statErr := os.Stat(p)
	switch {
	case statErr == nil && info.IsDir():
		base = p
		found, err = expand(base, "", []string{"**", "*"})
	case statErr == nil && info.Mode().IsRegular():
		base, found = filepath.Dir(p), []string{filepath.Base(p)}
	case statErr == nil:
		return "", nil, fmt.Errorf("%s isn't a file or folder", p)
	case errors.Is(statErr, fs.ErrNotExist) && strings.ContainsAny(p, `*?[{`):
		prefix := globPrefix(filepath.ToSlash(p))
		base = filepath.FromSlash(prefix + "/")
		found, err = expandAll(base, strings.TrimPrefix(filepath.ToSlash(p), prefix+"/"))
	default:
		return "", nil, statErr
	}
	if err != nil {
		return "", nil, err
	}
	slices.Sort(found)
	for _, name := range slices.Compact(found) {
		b, err := os.ReadFile(filepath.Join(base, filepath.FromSlash(name)))
		if err != nil {
			return "", nil, err
		}
		if utf8.Valid(b) {
			files = append(files, name)
		}
	}
	if len(files) == 0 {
		return "", nil, fmt.Errorf("no UTF-8 text files at %s", p)
	}
	return base, files, nil
}

// expandAll is expand for each of the glob's {a,b} alternatives. As in a git
// target, one with no wildcard is a plain path: a folder takes all in it.
func expandAll(base, glob string) ([]string, error) {
	var found []string
	for _, alt := range expandBraces(glob) {
		segs := strings.Split(alt, "/")
		globs := [][]string{segs}
		if !strings.ContainsAny(alt, "*?[") {
			globs = append(globs, append(slices.Clip(segs), "**"))
		}
		for _, g := range globs {
			f, err := expand(base, "", g)
			if err != nil {
				return nil, err
			}
			found = append(found, f...)
		}
	}
	return found, nil
}

// expand lists the regular files under base/dir that match the glob's segments,
// relative to base. filepath.Glob follows symlinks and has no **.
func expand(base, dir string, segs []string) ([]string, error) {
	seg, rest := segs[0], segs[1:]
	var found []string
	if seg == "**" {
		if len(rest) == 0 {
			rest = []string{"*"}
		}
		here, err := expand(base, dir, rest)
		if err != nil {
			return nil, err
		}
		found = here
	}
	entries, err := os.ReadDir(filepath.Join(base, filepath.FromSlash(dir)))
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, ".") && !strings.HasPrefix(seg, ".") {
			continue
		}
		next := rest
		if seg == "**" {
			next = segs
		} else if ok, err := path.Match(seg, name); err != nil {
			return nil, fmt.Errorf("glob %q: %w", seg, err)
		} else if !ok {
			continue
		}
		switch rel := path.Join(dir, name); {
		case e.IsDir() && len(next) > 0:
			sub, err := expand(base, rel, next)
			if err != nil {
				return nil, err
			}
			found = append(found, sub...)
		case e.Type().IsRegular() && len(next) == 0:
			found = append(found, rel)
		}
	}
	return found, nil
}
