package connector

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"unicode/utf8"
)

// isLocal reports whether git would read repo from this machine's disk, by git's
// own rule: anything but a URL or host:path.
func isLocal(repo string) bool {
	host, _, colon := strings.Cut(repo, ":")
	return strings.HasPrefix(repo, "file://") || filepath.IsAbs(repo) || !colon || strings.Contains(host, "/")
}

// isCheckout reports whether repo is a checkout's path, optionally with #<branch>.
// A file:// URL is cloned like a remote one.
func isCheckout(repo string) bool {
	return isLocal(repo) && !strings.HasPrefix(repo, "file://")
}

// checkout is a target whose repo is a checkout on this machine. It's read as it is
// on disk, uncommitted edits included, or with a branch, as that branch is on origin.
type checkout struct {
	dir, branch, path string
}

// parseCheckout parses "<dir>[#<branch>][//<path>]", or returns nil for any other repo.
func parseCheckout(target string) (*checkout, error) {
	repo, sub, err := splitTarget(target)
	if err != nil || !isCheckout(repo) {
		return nil, err
	}
	dir, branch, track := strings.Cut(repo, "#")
	if track && branch == "" {
		return nil, fmt.Errorf("git target %q names no branch after #", target)
	}
	dir, err = localPath(dir)
	return &checkout{dir: dir, branch: branch, path: sub}, err
}

// Untracked reports whether target is a checkout to read as it is on disk.
func Untracked(target string) bool {
	co, err := parseCheckout(target)
	return err == nil && co != nil && co.branch == ""
}

// Track is the git target that follows branch on the origin of target's checkout.
func Track(target, branch string) (string, error) {
	repo, _, err := splitTarget(target)
	if err != nil {
		return "", err
	}
	if !isCheckout(repo) {
		return "", errors.New("--track needs a local checkout; a repo's URL always follows its default branch")
	}
	if strings.Contains(repo, "#") {
		return "", fmt.Errorf("git target %q already names a branch after #", target)
	}
	return repo + "#" + branch + target[len(repo):], nil
}

// ApprovalText is the checkout's path with ~ expanded, and the branch when it
// tracks one. It's empty for a remote repo, which needs no approval (ADR 0008).
func (Git) ApprovalText(target string) (string, error) {
	repo, _, err := splitTarget(target)
	if err != nil || !isLocal(repo) {
		return "", err
	}
	co, err := parseCheckout(target)
	if err != nil {
		return "", err
	}
	if co == nil { // a file:// URL
		return target, nil
	}
	text := co.dir + target[len(repo):]
	if co.branch != "" {
		text += " (branch " + co.branch + " of its origin)"
	}
	return text, nil
}

func (co *checkout) preview() (Preview, error) {
	files, _, err := co.files(nil)
	p := Preview{Title: (&clone{repo: co.dir, path: co.path}).title()}
	for _, f := range files {
		p.Files = append(p.Files, f.name)
	}
	return p, err
}

func (co *checkout) pull(req Request) (Pull, error) {
	files, rec, err := co.files(req.PullRecord)
	if err != nil {
		return Pull{}, err
	}
	for _, f := range files {
		dst := filepath.Join(req.Dir, filepath.FromSlash(f.name))
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return Pull{}, err
		}
		if err := os.WriteFile(dst, f.data, 0o644); err != nil {
			return Pull{}, err
		}
	}
	return Pull{Complete: files != nil, PullRecord: rec}, nil
}

type textFile struct {
	name string // relative to the target's folder
	data []byte
}

// files reads the target's UTF-8 regular files and its new pull record. No files
// means nothing changed since the last record. Matching nothing is an error, so a
// checkout that moved never empties the source's raw folder.
func (co *checkout) files(last json.RawMessage) ([]textFile, json.RawMessage, error) {
	// Paths in a target start at the top of the checkout.
	up, err := runGit(co.dir, "rev-parse", "--show-cdup")
	if err != nil {
		return nil, nil, fmt.Errorf("%s: %w", co.dir, err)
	}
	if up = strings.TrimSpace(up); up != "" {
		return nil, nil, fmt.Errorf("%s is inside a checkout; use %s and put the rest after //", co.dir, filepath.Join(co.dir, up))
	}
	var files []textFile
	rec := noRecord
	if co.branch == "" {
		files, err = co.onDisk()
	} else {
		files, rec, err = co.onBranch(last)
		if err == nil && files == nil {
			return nil, last, nil
		}
	}
	if err != nil {
		return nil, nil, err
	}
	base := globPrefix(co.path)
	if len(files) == 1 && files[0].name == co.path {
		base = strings.TrimPrefix(path.Dir(co.path), ".")
	}
	var text []textFile
	for _, f := range files {
		if utf8.Valid(f.data) {
			f.name = strings.TrimPrefix(strings.TrimPrefix(f.name, base), "/")
			text = append(text, f)
		}
	}
	if text == nil {
		return nil, nil, fmt.Errorf("%s has no UTF-8 text files at %q", co.dir, co.path)
	}
	return text, rec, nil
}

// matches reports whether the target covers name, a path from the checkout's top.
func (co *checkout) matches(name string) bool {
	if globPrefix(co.path) != co.path {
		return matchGlob(co.path, name)
	}
	return co.path == "" || name == co.path || strings.HasPrefix(name, co.path+"/")
}

// onDisk reads the working tree, except what git ignores.
func (co *checkout) onDisk() ([]textFile, error) {
	out, err := runGit(co.dir, "ls-files", "-z", "--cached", "--others", "--exclude-standard")
	if err != nil {
		return nil, err
	}
	// A Root refuses a folder swapped for a symlink that leads outside the checkout.
	root, err := os.OpenRoot(co.dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	names := strings.Split(out, "\x00")
	slices.Sort(names) // an unmerged file is listed once per side
	var files []textFile
	for _, name := range slices.Compact(names) {
		if name == "" || !co.matches(name) {
			continue
		}
		info, err := root.Lstat(name)
		if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
			continue // deleted, but not committed yet
		}
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() {
			continue
		}
		b, err := root.ReadFile(name)
		if err != nil {
			return nil, err
		}
		files = append(files, textFile{name, b})
	}
	return files, nil
}

// onBranch fetches the branch from origin and reads it from there. It returns no
// files and no error when they're the ones last records.
//
// The fetch writes objects and one ref of loremd's own, refs/loremd/<branch>. The
// flags keep git from also updating origin/<branch>, tags or FETCH_HEAD, pruning,
// or starting a gc.
func (co *checkout) onBranch(last json.RawMessage) ([]textFile, json.RawMessage, error) {
	src, ref := "refs/heads/"+co.branch, "refs/loremd/"+co.branch
	// A branch from a pushed page mustn't smuggle another refspec into the fetch.
	if _, err := runGit(co.dir, "check-ref-format", src); err != nil {
		return nil, nil, fmt.Errorf("%q isn't a branch name", co.branch)
	}
	if _, err := runGit(co.dir, "fetch", "--quiet", "--no-tags", "--no-prune", "--no-write-fetch-head", "--no-auto-gc",
		"--no-recurse-submodules", "--refmap=", "origin", "+"+src+":"+ref); err != nil {
		return nil, nil, err
	}
	out, err := runGit(co.dir, "ls-tree", "-r", "-z", ref)
	if err != nil {
		return nil, nil, err
	}
	h := sha256.New()
	var files []textFile
	var ids strings.Builder
	for _, line := range strings.Split(out, "\x00") {
		// <mode> SP <type> SP <hash> TAB <path>; symlinks and submodules are skipped.
		meta, name, ok := strings.Cut(line, "\t")
		if f := strings.Fields(meta); ok && len(f) == 3 && f[1] == "blob" && f[0] != "120000" && co.matches(name) {
			files = append(files, textFile{name: name})
			fmt.Fprintln(&ids, f[2])
			fmt.Fprintf(h, "%s\t%s\n", meta, name)
		}
	}
	if files == nil {
		return nil, nil, fmt.Errorf("%s has no files at %q on branch %s of its origin", co.dir, co.path, co.branch)
	}
	now := gitRecord{Files: hex.EncodeToString(h.Sum(nil))}
	var was gitRecord
	if json.Unmarshal(last, &was) == nil && was == now {
		return nil, nil, nil
	}
	blobs, err := runGitInput(co.dir, ids.String(), "cat-file", "--batch")
	if err != nil {
		return nil, nil, err
	}
	for i := range files {
		// <hash> SP blob SP <size> LF <content> LF
		head, rest, _ := strings.Cut(blobs, "\n")
		f := strings.Fields(head)
		if len(f) != 3 {
			return nil, nil, fmt.Errorf("git can't read %s: %s", files[i].name, head)
		}
		size, err := strconv.Atoi(f[2])
		if err != nil || size >= len(rest) {
			return nil, nil, fmt.Errorf("git can't read %s: %s", files[i].name, head)
		}
		files[i].data, blobs = []byte(rest[:size]), rest[size+1:]
	}
	rec, err := json.Marshal(now)
	return files, rec, err
}
