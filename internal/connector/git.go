package connector

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// Git is the built-in git connector. Its target is a repo, optionally followed by
// //<path> to a folder or file in it, as in go-getter: https://host/org/repo//docs.
// It pulls the default branch's UTF-8 files; anything else is skipped.
// Its pull record is the git hash of the target's tree, so changes elsewhere in
// the repo don't count as changes to the source.
type Git struct{}

type gitRecord struct {
	Tree string `json:"tree"`
}

func (Git) Describe() (Description, error) {
	return Description{Protocol: Protocol, SourceKind: "git", Summary: "A folder or file in a git repo: <repo>[//<path>]"}, nil
}

func (Git) Preview(req Request) (Preview, error) {
	c, err := cloneTarget(req.Target)
	if err != nil {
		return Preview{}, err
	}
	defer os.RemoveAll(c.dir)
	_, files, err := c.files()
	return Preview{Title: c.title(), Files: files}, err
}

func (Git) Pull(req Request) (Pull, error) {
	c, err := cloneTarget(req.Target)
	if err != nil {
		return Pull{}, err
	}
	defer os.RemoveAll(c.dir)
	var last gitRecord
	if json.Unmarshal(req.PullRecord, &last) == nil && last.Tree == c.tree {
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
	rec, err := json.Marshal(gitRecord{Tree: c.tree})
	return Pull{Complete: true, PullRecord: rec}, err
}

// splitTarget splits "<repo>//<path>" at the first // after any scheme's ://.
func splitTarget(target string) (repo, path string, err error) {
	start := 0
	if i := strings.Index(target, "://"); i >= 0 {
		start = i + 3
	}
	repo = target
	if i := strings.Index(target[start:], "//"); i >= 0 {
		repo, path = target[:start+i], strings.Trim(target[start+i+2:], "/")
	}
	if repo == "" {
		return "", "", fmt.Errorf("git target %q names no repo", target)
	}
	if path != "" && !filepath.IsLocal(path) {
		return "", "", fmt.Errorf("git target %q: the path must stay inside the repo", target)
	}
	return repo, path, nil
}

type clone struct {
	repo, path, dir, tree string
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
	c := &clone{repo: repo, path: path, dir: dir}
	if _, err = runGit("", "clone", "--quiet", "--depth", "1", "--filter=blob:none", "--no-checkout", "--", repo, dir); err == nil {
		if c.tree, err = runGit(dir, "rev-parse", "--verify", "--quiet", "HEAD:"+path); err != nil {
			err = fmt.Errorf("%s has no %q on its default branch", repo, path)
		}
	}
	if err != nil {
		os.RemoveAll(dir)
		return nil, err
	}
	c.tree = strings.TrimSpace(c.tree)
	return c, nil
}

// files checks out the target and lists its UTF-8 regular files, relative to base.
func (c *clone) files() (base string, files []string, err error) {
	pathspec := c.path
	if pathspec == "" {
		pathspec = "."
	}
	if _, err := runGit(c.dir, "checkout", "--quiet", "HEAD", "--", pathspec); err != nil {
		return "", nil, err
	}
	root := filepath.Join(c.dir, filepath.FromSlash(c.path))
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
	return base, files, err
}

// title is the repo's name followed by the path's parts: "payments docs adr".
func (c *clone) title() string {
	name := strings.TrimSuffix(strings.TrimRight(c.repo, "/"), ".git")
	parts := []string{name[strings.LastIndexAny(name, "/:")+1:]}
	if c.path != "" {
		parts = append(parts, strings.Split(c.path, "/")...)
	}
	return strings.Join(parts, " ")
}

func runGit(dir string, args ...string) (string, error) {
	// git -C "" leaves the working directory unchanged.
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	// Never stop to ask for credentials. Targets can arrive from a teammate's push;
	// git's default protocol.allow already refuses command-running transports (ADR 0008).
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	out, err := cmd.Output()
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return "", fmt.Errorf("git %s: %s", args[0], strings.TrimSpace(string(ee.Stderr)))
	}
	return string(out), err
}
