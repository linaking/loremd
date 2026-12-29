package connector

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// Git is the built-in git connector. Its target is a repo, optionally followed by
// //<path> to a folder or file in it, as in go-getter: https://host/org/repo//docs.
// The path may be a glob with * ? [..] ** and {a,b}: repo//docs/{dev,ops}/**/*.md.
// It pulls the default branch's UTF-8 files; anything else is skipped.
//
// A repo that's a local path is the user's checkout: see checkout.go.
//
// Its pull record is the git hash of the target's tree, or for a glob a hash of
// the matched paths and blob hashes, so changes elsewhere in the repo don't count
// as changes to the source.
//
// Preview of a remote repo keeps its clone, for a Pull of the same target to
// take the same commit from. Close removes it.
type Git struct{ kept *clone }

type gitRecord struct {
	Tree  string `json:"tree,omitempty"`
	Files string `json:"files,omitempty"`
}

func (Git) Describe() (Description, error) {
	return Description{Protocol: Protocol, SourceKind: "git", Summary: "A folder, file or glob in a git repo: <repo>[//<path>], where <repo> is a URL, or a local checkout as an absolute path or one starting with ~/"}, nil
}

func (g *Git) Preview(req Request) (Preview, error) {
	if co, err := parseCheckout(req.Target); err != nil {
		return Preview{}, err
	} else if co != nil {
		return co.preview()
	}
	if err := g.Close(); err != nil {
		return Preview{}, err
	}
	c, err := cloneTarget(req.Target)
	if err != nil {
		return Preview{}, err
	}
	g.kept = c
	_, files, err := c.files()
	return Preview{Title: c.title(), Files: files}, err
}

// Close removes the clone Preview kept.
func (g *Git) Close() error {
	if g.kept == nil {
		return nil
	}
	dir := g.kept.dir
	g.kept = nil
	return os.RemoveAll(dir)
}

func (g *Git) Pull(req Request) (Pull, error) {
	if co, err := parseCheckout(req.Target); err != nil {
		return Pull{}, err
	} else if co != nil {
		return co.pull(req)
	}
	c := g.kept
	if c == nil || c.target != req.Target {
		var err error
		if c, err = cloneTarget(req.Target); err != nil {
			return Pull{}, err
		}
		defer os.RemoveAll(c.dir)
	}
	var last gitRecord
	if json.Unmarshal(req.PullRecord, &last) == nil && last == c.rec {
		return Pull{PullRecord: req.PullRecord}, nil
	}
	base, files, err := c.files()
	if err != nil {
		return Pull{}, err
	}
	for _, f := range files {
		b, err := os.ReadFile(filepath.Join(base, filepath.FromSlash(f)))
		if err != nil {
			return Pull{}, err
		}
		dst := filepath.Join(req.Dir, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return Pull{}, err
		}
		if err := os.WriteFile(dst, b, 0o644); err != nil {
			return Pull{}, err
		}
	}
	rec, err := json.Marshal(c.rec)
	return Pull{Complete: true, PullRecord: rec}, err
}

// splitTarget splits "<repo>//<path>" at the first // after any scheme's ://.
func splitTarget(target string) (repo, sub string, err error) {
	start := 0
	if i := strings.Index(target, "://"); i >= 0 {
		start = i + 3
	}
	repo = target
	if i := strings.Index(target[start:], "//"); i >= 0 {
		repo, sub = target[:start+i], strings.Trim(target[start+i+2:], "/")
	}
	if repo == "" {
		return "", "", fmt.Errorf("git target %q names no repo", target)
	}
	if sub != "" && !filepath.IsLocal(sub) {
		return "", "", fmt.Errorf("git target %q: the path must stay inside the repo", target)
	}
	for _, p := range expandBraces(sub) {
		if _, err := path.Match(p, ""); err != nil {
			return "", "", fmt.Errorf("git target %q: bad glob", target)
		}
	}
	return repo, sub, nil
}

// globPrefix is the leading folders of p that hold no glob syntax; a plain path is its own prefix.
func globPrefix(p string) string {
	segs := strings.Split(p, "/")
	for i, s := range segs {
		if strings.ContainsAny(s, "*?[{") {
			return strings.Join(segs[:i], "/")
		}
	}
	return p
}

// expandBraces expands {a,b} alternatives, nested ones too: "{x,y/{a,b}}" gives x, y/a, y/b.
func expandBraces(s string) []string {
	i := strings.IndexByte(s, '{')
	if i < 0 {
		return []string{s}
	}
	depth, start := 0, i+1
	var alts []string
	for j := i; j < len(s); j++ {
		switch s[j] {
		case '{':
			depth++
		case ',':
			if depth == 1 {
				alts, start = append(alts, s[start:j]), j+1
			}
		case '}':
			if depth--; depth == 0 {
				var out []string
				for _, a := range append(alts, s[start:j]) {
					out = append(out, expandBraces(s[:i]+a+s[j+1:])...)
				}
				return out
			}
		}
	}
	return []string{s} // an unclosed { is literal
}

// matchGlob reports whether the slash-separated name matches pattern, where **
// as a whole segment matches any number of folders. An alternative with no
// wildcard, such as docs/{a,b}, is a plain path: a folder takes all in it.
func matchGlob(pattern, name string) bool {
	for _, p := range expandBraces(pattern) {
		if !strings.ContainsAny(p, "*?[") && strings.HasPrefix(name, p+"/") ||
			matchSegs(strings.Split(p, "/"), strings.Split(name, "/")) {
			return true
		}
	}
	return false
}

func matchSegs(pat, name []string) bool {
	for len(pat) > 0 {
		if pat[0] == "**" {
			for i := 0; i <= len(name); i++ {
				if matchSegs(pat[1:], name[i:]) {
					return true
				}
			}
			return false
		}
		if len(name) == 0 {
			return false
		}
		if ok, _ := path.Match(pat[0], name[0]); !ok {
			return false
		}
		pat, name = pat[1:], name[1:]
	}
	return len(name) == 0
}

type clone struct {
	target, repo, path, dir string
	// matched lists a glob target's files, relative to its prefix; nil for a plain path.
	matched []string
	// blobs are the matched files' blob hashes.
	blobs []string
	rec   gitRecord
	// base and found are files' answer, once the target is checked out.
	base  string
	found []string
}

// cloneTarget makes a shallow clone without checking anything out, and finds
// the target's tree. The caller removes c.dir.
func cloneTarget(target string) (*clone, error) {
	repo, path, err := splitTarget(target)
	if err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp("", "loremd-git-")
	if err != nil {
		return nil, err
	}
	c := &clone{target: target, repo: repo, path: path, dir: dir}
	prefix := globPrefix(path)
	var tree string
	// Clone from the empty dir, so no folder where loremd runs can pass for a remote repo.
	if _, err = runGit(dir, "clone", "--quiet", "--depth", "1", "--filter=blob:none", "--no-checkout", "--", repo, dir); err == nil {
		if tree, err = runGit(dir, "rev-parse", "--verify", "--quiet", "HEAD:"+prefix); err != nil {
			err = fmt.Errorf("%s has no %q on its default branch", repo, prefix)
		}
	}
	if err == nil {
		c.rec.Tree = strings.TrimSpace(tree)
		if prefix != path {
			err = c.match(strings.TrimPrefix(strings.TrimPrefix(path, prefix), "/"))
		}
	}
	if err != nil {
		os.RemoveAll(dir)
		return nil, err
	}
	return c, nil
}

// match lists the files under the prefix's tree that match glob, without fetching
// any blob, and sets the record to a hash of their paths and blob hashes.
func (c *clone) match(glob string) error {
	out, err := runGit(c.dir, "ls-tree", "-r", "-z", c.rec.Tree)
	if err != nil {
		return err
	}
	h := sha256.New()
	for _, line := range strings.Split(out, "\x00") {
		// <mode> SP <type> SP <hash> TAB <path>; symlinks and submodules are skipped.
		meta, name, ok := strings.Cut(line, "\t")
		if f := strings.Fields(meta); !ok || len(f) != 3 || f[1] != "blob" || f[0] == "120000" || !matchGlob(glob, name) {
			continue
		}
		c.matched = append(c.matched, name)
		c.blobs = append(c.blobs, strings.Fields(meta)[2])
		fmt.Fprintf(h, "%s\t%s\n", meta, name)
	}
	if c.matched == nil {
		return fmt.Errorf("%s has no files matching %q on its default branch", c.repo, c.path)
	}
	c.rec = gitRecord{Files: hex.EncodeToString(h.Sum(nil))}
	return nil
}

// fetch gets the target's blobs in one request, so that checkout doesn't fetch
// them one at a time.
func (c *clone) fetch() error {
	blobs := c.blobs
	if c.matched == nil {
		out, err := runGit(c.dir, "ls-tree", "-r", "-z", "HEAD", "--", cmp.Or(c.path, "."))
		if err != nil {
			return err
		}
		for _, line := range strings.Split(out, "\x00") {
			meta, _, _ := strings.Cut(line, "\t")
			if f := strings.Fields(meta); len(f) == 3 && f[1] == "blob" {
				blobs = append(blobs, f[2])
			}
		}
	}
	if len(blobs) == 0 {
		return nil // fetch with no IDs would fetch the branches
	}
	// An error is only logged: checkout still fetches whatever is missing.
	_, _ = runGitInput(c.dir, strings.Join(blobs, "\n"), "-c", "fetch.negotiationAlgorithm=noop", "fetch",
		"--no-tags", "--no-write-fetch-head", "--recurse-submodules=no", "--filter=blob:none", "--stdin", "origin")
	return nil
}

// files checks out the target and lists its UTF-8 regular files, relative to base.
func (c *clone) files() (base string, files []string, err error) {
	if c.base != "" {
		return c.base, c.found, nil
	}
	if err := c.fetch(); err != nil {
		return "", nil, err
	}
	prefix := globPrefix(c.path)
	args := []string{"checkout", "--quiet", "HEAD", "--", cmp.Or(c.path, ".")}
	if c.matched != nil {
		// Only the matched files are checked out, so the walk below finds just them.
		specs := make([]string, len(c.matched))
		for i, m := range c.matched {
			specs[i] = ":(literal)" + path.Join(prefix, m)
		}
		list := filepath.Join(c.dir, ".git", "loremd-pathspecs")
		if err := os.WriteFile(list, []byte(strings.Join(specs, "\x00")), 0o644); err != nil {
			return "", nil, err
		}
		args = []string{"checkout", "--quiet", "HEAD", "--pathspec-from-file=" + list, "--pathspec-file-nul"}
	}
	if _, err := runGit(c.dir, args...); err != nil {
		return "", nil, err
	}
	root := filepath.Join(c.dir, filepath.FromSlash(prefix))
	info, err := os.Lstat(root)
	if err != nil {
		return "", nil, err
	}
	base = root
	if !info.IsDir() {
		base = filepath.Dir(root)
	}
	err = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && p == filepath.Join(c.dir, ".git") {
			return filepath.SkipDir
		}
		if !d.Type().IsRegular() {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil || !utf8.Valid(b) {
			return err
		}
		rel, err := filepath.Rel(base, p)
		files = append(files, filepath.ToSlash(rel))
		return err
	})
	if err == nil {
		c.base, c.found = base, files
	}
	return base, files, err
}

// title is the repo's name followed by the path's parts before any glob: "payments docs adr".
func (c *clone) title() string {
	name := strings.TrimSuffix(strings.TrimRight(c.repo, "/"), ".git")
	parts := []string{name[strings.LastIndexAny(name, "/:")+1:]}
	if p := globPrefix(c.path); p != "" {
		parts = append(parts, strings.Split(p, "/")...)
	}
	return strings.Join(parts, " ")
}

func runGit(dir string, args ...string) (string, error) { return runGitInput(dir, "", args...) }

func runGitInput(dir, stdin string, args ...string) (string, error) {
	// A checkout's own config could name an fsmonitor command, and a preview runs before any approval.
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "core.fsmonitor=false"}, args...)...)
	cmd.Stdin = strings.NewReader(stdin)
	// Never stop to ask for credentials. Targets can arrive from a teammate's push;
	// git's default protocol.allow already refuses command-running transports (ADR 0008).
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	start := time.Now()
	out, err := cmd.Output()
	slog.Debug("exec", "argv", redact(cmd.Args), "dir", cmd.Dir, "exit", cmd.ProcessState.ExitCode(), "took", time.Since(start), "err", err)
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return "", fmt.Errorf("git %s: %s", args[0], strings.TrimSpace(string(ee.Stderr)))
	}
	return string(out), err
}

// redact hides credentials in URL arguments, such as a token in a clone URL.
func redact(args []string) []string {
	out := slices.Clone(args)
	for i, a := range out {
		// Not url.Redacted: it keeps a token given as the user name.
		if u, err := url.Parse(a); err == nil && u.User != nil {
			u.User = url.User("redacted")
			out[i] = u.String()
		}
	}
	return out
}
