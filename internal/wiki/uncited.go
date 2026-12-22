package wiki

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// UncitedFile records the uncited claims a wiki had when it was created, so
// lint doesn't fail on them (ADR 0010). It only shrinks.
const UncitedFile = "uncited.txt"

const uncitedHeader = `# Uncited claims that were in this wiki before loremd checked citations.
# Lint doesn't report them. Each line is a hash of a claim's text, then its page.
# loremd commit removes a line once its claim is cited or gone. Never add lines.
`

var uncitedLineRE = regexp.MustCompile(`^[0-9a-f]{12} \S.*$`)

// uncitedKey is a claim's line in uncited.txt: a hash of its text, ignoring
// how it's wrapped, then its page's name.
func uncitedKey(page, text string) string {
	sum := sha256.Sum256([]byte(strings.Join(strings.Fields(text), " ")))
	return hex.EncodeToString(sum[:])[:12] + " " + page
}

// readUncited counts uncited.txt's entries. A missing file has none.
func (w *Wiki) readUncited() (map[string]int, error) {
	b, err := os.ReadFile(filepath.Join(w.Root, UncitedFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	counts := map[string]int{}
	for i, line := range strings.Split(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if !uncitedLineRE.MatchString(line) {
			return nil, fmt.Errorf("%s:%d: want a 12-character hash, a space and a page name", UncitedFile, i+1)
		}
		counts[line]++
	}
	return counts, nil
}

// writeUncited writes keys to uncited.txt, sorted by page then hash. flag
// adds to the os.OpenFile flags, so os.O_EXCL refuses an existing file.
func (w *Wiki) writeUncited(keys []string, flag int) error {
	slices.SortFunc(keys, func(a, b string) int {
		if c := strings.Compare(a[13:], b[13:]); c != 0 {
			return c
		}
		return strings.Compare(a, b)
	})
	f, err := os.OpenFile(filepath.Join(w.Root, UncitedFile), os.O_WRONLY|os.O_CREATE|os.O_TRUNC|flag, 0o644)
	if err != nil {
		return err
	}
	_, err = f.WriteString(uncitedHeader + strings.Join(keys, "\n") + "\n")
	return errors.Join(err, f.Close())
}

func keys(ps []Problem) []string {
	var ks []string
	for _, p := range ps {
		if p.key != "" {
			ks = append(ks, p.key)
		}
	}
	return ks
}

// RecordUncited creates uncited.txt from every uncited claim lint finds, and
// returns how many it recorded. It refuses if the file already exists.
func (w *Wiki) RecordUncited() (int, error) {
	if _, err := os.Stat(filepath.Join(w.Root, UncitedFile)); !errors.Is(err, fs.ErrNotExist) {
		if err == nil {
			err = fmt.Errorf("%s already exists, and it only shrinks: cite claims instead", UncitedFile)
		}
		return 0, err
	}
	problems, _, err := w.Lint()
	if err != nil {
		return 0, err
	}
	ks := keys(problems)
	if len(ks) == 0 {
		return 0, errors.New("no uncited claims to record")
	}
	if err := w.writeUncited(ks, os.O_EXCL); err != nil {
		return 0, err
	}
	return len(ks), nil
}

// PruneUncited keeps only the entries in known, what Lint just matched to
// claims, dropping those whose claim is cited or gone. It removes the file
// once it's empty.
func (w *Wiki) PruneUncited(known []Problem) error {
	counts, err := w.readUncited()
	if err != nil || counts == nil {
		return err
	}
	ks := keys(known)
	total := 0
	for _, n := range counts {
		total += n
	}
	switch {
	case len(ks) == total:
		return nil // known is a subset of the entries, so nothing was dropped
	case len(ks) == 0:
		return os.Remove(filepath.Join(w.Root, UncitedFile))
	}
	return w.writeUncited(ks, 0)
}
