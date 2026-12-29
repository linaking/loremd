package wiki

import (
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strings"
)

// RawFile is a source's raw file and how it stands against what was ingested.
type RawFile struct {
	Path string // wiki-relative
	// Status is "new", "changed", "partly ingested" or "deleted", and "" once ingested.
	Status string
	state  string // its entry on the summary page
}

// RawStatus lists the raw files of srcs, those dropped into raw/ and not yet
// adopted, and those deleted since they were ingested.
func (w *Wiki) RawStatus(srcs []*Source) ([]RawFile, error) {
	dropped, err := w.Dropped()
	if err != nil {
		return nil, err
	}
	var out []RawFile
	for _, s := range slices.Concat(srcs, dropped) {
		files, err := w.rawFiles(s)
		if err != nil {
			return nil, err
		}
		for _, f := range files {
			r := RawFile{Path: f.at, state: f.state}
			if f.hash == "" {
				r.Path = s.Raw + "/" + f.path
			}
			switch {
			case s.Index: // never ingested, so nothing is pending
			case f.hash == "":
				r.Status = "deleted"
			case !f.pending():
			case f.state == "":
				r.Status = "new"
			case strings.HasPrefix(f.state, f.hash+"#"):
				r.Status = "partly ingested"
			default:
				r.Status = "changed"
			}
			out = append(out, r)
		}
	}
	return out, nil
}

// PendingDiff is git's diff of a raw file from the version last ingested, which
// is found in history by its hash. It's "" when no commit holds that version.
// shortcut: history under a renamed source's old folder isn't searched.
func (w *Wiki) PendingDiff(f RawFile) (string, error) {
	want, _, _ := strings.Cut(f.state, "#")
	if want == "" {
		return "", nil
	}
	revs, err := w.git("log", "--format=%H", "--", f.Path)
	if err != nil {
		return "", err
	}
	for _, rev := range strings.Fields(revs) {
		// --filters gives the bytes a checkout would, which are what was hashed.
		old, err := w.git("cat-file", "--filters", rev+":./"+f.Path)
		if err != nil {
			continue // the commit that deleted it
		}
		if sum := sha256.Sum256([]byte(old)); hex.EncodeToString(sum[:])[:12] == want {
			return w.git("diff", "--no-color", "--no-ext-diff", "--no-textconv", rev, "--", f.Path)
		}
	}
	return "", nil
}
