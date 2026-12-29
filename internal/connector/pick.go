package connector

import (
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// CheckoutFiles returns the top of the checkout that holds dir, and the files in it
// that git doesn't ignore, as slash-separated paths from the top.
func CheckoutFiles(dir string) (top string, files []string, err error) {
	out, err := runGit(dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", nil, fmt.Errorf("%s isn't in a git checkout", dir)
	}
	top = filepath.FromSlash(strings.TrimRight(out, "\r\n"))
	out, err = runGit(top, "ls-files", "-z", "--cached", "--others", "--exclude-standard")
	if err != nil {
		return "", nil, err
	}
	return top, strings.Split(strings.TrimRight(out, "\x00"), "\x00"), nil
}

// FileTarget is the one file target that names exactly the picked absolute paths.
func FileTarget(picks []string) (string, error) {
	slashed := make([]string, len(picks))
	for i, p := range picks {
		if err := storable(p, ""); err != nil {
			return "", err
		}
		slashed[i] = filepath.ToSlash(p)
	}
	parent, rels := commonParent(slashed)
	if len(rels) == 1 {
		return picks[0], nil // an existing path is read literally
	}
	if err := storable(parent, "*?[{"); err != nil {
		return "", err
	}
	for _, r := range rels {
		if err := storable(r, `*?[{},\`); err != nil {
			return "", err
		}
	}
	return filepath.FromSlash(strings.TrimSuffix(parent, "/")) + "/{" + strings.Join(rels, ",") + "}", nil
}

// CheckoutTarget is the one git target that names exactly the picked paths of the
// checkout at dir. The paths are slash-separated from its top, which is "".
func CheckoutTarget(dir string, picks []string) (string, error) {
	if err := storable(dir, "#"); err != nil {
		return "", err
	}
	if strings.Contains(dir, "//") {
		return "", fmt.Errorf("%q can't be a git target: // ends the repo", dir)
	}
	if slices.Contains(picks, "") {
		return dir, nil
	}
	parent, rels := commonParent(picks)
	bad, sub := "*?[{", rels[0]
	if len(rels) == 1 {
		sub = path.Join(parent, rels[0])
	} else {
		bad = `*?[{},\`
		if err := storable(parent, `*?[{\`); err != nil {
			return "", err
		}
		sub = path.Join(parent, "{"+strings.Join(rels, ",")+"}")
	}
	for _, r := range rels {
		if err := storable(r, bad); err != nil {
			return "", err
		}
	}
	if len(rels) == 1 {
		if err := storable(sub, bad); err != nil {
			return "", err
		}
	}
	target := dir + "//" + sub
	_, _, err := splitTarget(target)
	return target, err
}

// storable reports why name can't be written in a target to match only itself.
func storable(name, syntax string) error {
	if !utf8.ValidString(name) || strings.ContainsFunc(name, unicode.IsControl) {
		return errors.New("a name with control characters or invalid UTF-8 can't be stored")
	}
	if i := strings.IndexAny(name, syntax); i >= 0 {
		return fmt.Errorf("%q can't be stored: %q would be read as target syntax", name, name[i:i+1])
	}
	return nil
}

// commonParent splits sorted, distinct slash paths into the folder they share and
// their paths inside it.
func commonParent(picks []string) (parent string, rels []string) {
	picks = slices.Compact(slices.Sorted(slices.Values(picks)))
	parent = path.Dir(picks[0])
	for _, p := range picks {
		for parent != path.Dir(parent) && !strings.HasPrefix(p, strings.TrimSuffix(parent, "/")+"/") {
			parent = path.Dir(parent)
		}
	}
	if parent == "." {
		parent = ""
	}
	for _, p := range picks {
		rels = append(rels, strings.TrimPrefix(strings.TrimPrefix(p, parent), "/"))
	}
	return parent, rels
}
