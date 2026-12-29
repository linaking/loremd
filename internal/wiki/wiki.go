// Package wiki is loremd's on-disk wiki: its schema, index, log, lock and git commits.
package wiki

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
)

// ConfigFile marks a directory as a wiki and holds what the CLI reads of its schema.
const ConfigFile = "loremd.toml"

// PageKind is what a page is, with a one-line description. Its abbreviation starts
// the file name of each of its pages.
type PageKind struct {
	Name         string `toml:"name"`
	Abbreviation string `toml:"abbreviation"`
	Description  string `toml:"description"`
}

// Config is loremd.toml, the part of the schema the CLI reads.
type Config struct {
	ID        string     `toml:"id"`
	PageKinds []PageKind `toml:"kinds"`
	Limits    struct {
		BatchBytes int64 `toml:"batch_bytes"`
		SplitBytes int64 `toml:"split_bytes"`
	} `toml:"limits"`
}

// Wiki is one wiki on disk, rooted at Root.
type Wiki struct {
	Root   string
	Config Config
}

// Abs is filepath.Abs, after expanding a leading ~ that no shell did: one typed
// at a prompt, quoted, or set in LOREMD_WIKI.
func Abs(path string) (string, error) {
	if path == "~" || strings.HasPrefix(path, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		path = home + path[1:]
	}
	return filepath.Abs(path)
}

// Open loads the wiki rooted at dir. A directory is a wiki when it holds loremd.toml.
func Open(dir string) (*Wiki, error) {
	root, err := Abs(dir)
	if err != nil {
		return nil, err
	}
	w := &Wiki{Root: root}
	if _, err := toml.DecodeFile(filepath.Join(root, ConfigFile), &w.Config); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("%s is not a wiki (no %s)", root, ConfigFile)
		}
		return nil, fmt.Errorf("reading %s: %w", ConfigFile, err)
	}
	if err := w.Config.checkPageKinds(); err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Join(root, ConfigFile), err)
	}
	return w, nil
}

// checkPageKinds checks that every page kind, the built-in summary included, has an
// abbreviation that works at the start of a file name.
func (c *Config) checkPageKinds() error {
	for _, k := range c.PageKinds {
		a := k.Abbreviation
		if a == "" {
			return fmt.Errorf("page kind %q has no abbreviation; add one, like abbreviation = \"ent\"", k.Name)
		}
		// A hyphen would make it unclear where the abbreviation ends and the title starts.
		if ValidName(a) != nil || strings.TrimSpace(a) != a || strings.Contains(a, "-") {
			return fmt.Errorf("page kind %q can't have the abbreviation %q: it must not start with a dot, start or end with a space, or contain - or any of %s", k.Name, a, bannedNameChars)
		}
	}
	if c.abbreviation(SummaryPageKind) == "" {
		return fmt.Errorf("no page kind %q; add it back, with an abbreviation", SummaryPageKind)
	}
	return nil
}

// abbreviation is a page kind's abbreviation, or "" for a kind the schema doesn't have.
func (c *Config) abbreviation(kind string) string {
	for _, k := range c.PageKinds {
		if k.Name == kind {
			return k.Abbreviation
		}
	}
	return ""
}

// PageName is the name, and so the file name, of a page of kind titled title.
func (w *Wiki) PageName(kind, title string) string {
	return w.Config.abbreviation(kind) + "-" + title
}

// title is a page's name without its page kind's abbreviation.
func (w *Wiki) title(name string) string {
	abbreviation, title, _ := strings.Cut(name, "-")
	if title != "" && slices.ContainsFunc(w.Config.PageKinds, func(k PageKind) bool { return k.Abbreviation == abbreviation }) {
		return title
	}
	return name
}

// PagesDir is the one folder every page is in.
const PagesDir = "pages"

// Link is a Markdown link, from one page to the page named name, that shows its title.
func (w *Wiki) Link(name string) string {
	return "[" + w.title(name) + "](" + destination(name+".md") + ")"
}

// rootLink is Link for index.md and log.md, which sit above the pages.
func (w *Wiki) rootLink(name string) string {
	return "[" + w.title(name) + "](" + destination(PagesDir+"/"+name+".md") + ")"
}

// destination writes a path as a link destination, which needs <> around spaces.
func destination(path string) string {
	if strings.ContainsAny(path, " ()") {
		return "<" + path + ">"
	}
	return path
}

// Init starts a wiki in dir, committing whatever dir already holds along with
// the new schema, index and log. Inside another git repo, that repo tracks the
// wiki, unless it ignores dir: then the wiki gets a repo of its own and ignored
// is true. dir must not be a repo's top level.
// If any step fails, Init removes what it created so it can be retried.
func Init(dir, name string) (_ *Wiki, ignored bool, err error) {
	root, err := Abs(dir)
	if err != nil {
		return nil, false, err
	}
	if _, err := os.Stat(filepath.Join(root, ConfigFile)); err == nil {
		return nil, false, fmt.Errorf("%s is already a wiki", root)
	}
	if _, err := os.Stat(filepath.Join(root, ".git")); err == nil {
		return nil, false, fmt.Errorf("%s is already a git repo; give the wiki a folder of its own, such as %s", root, filepath.Join(root, "wiki"))
	}
	// Init writes these, and removes them if it fails, so it must never find them already there.
	created := []string{".git", ConfigFile, "schema.md", ".gitignore", "log.md", "index.md"}
	for _, f := range created[1:] {
		if _, err := os.Stat(filepath.Join(root, f)); err == nil {
			return nil, false, fmt.Errorf("%s already has a %s; move it aside first", root, f)
		}
	}
	id := make([]byte, 16)
	if _, err := rand.Read(id); err != nil {
		return nil, false, err
	}
	_, statErr := os.Stat(root)
	createdRoot := errors.Is(statErr, fs.ErrNotExist)
	if err := os.MkdirAll(root, 0o755); err != nil {
		return nil, false, err
	}
	var w *Wiki
	nested := false
	defer func() {
		if err == nil {
			return
		}
		if nested {
			// Unstage what the failed commit added, while the folder is still there.
			_, resetErr := w.git("reset", "-q", "--", ".")
			err = errors.Join(err, resetErr)
		}
		if createdRoot {
			os.RemoveAll(root)
			return
		}
		for _, f := range created {
			os.RemoveAll(filepath.Join(root, f))
		}
	}()
	files := map[string]string{
		ConfigFile:   fmt.Sprintf(defaultConfig, hex.EncodeToString(id)),
		"schema.md":  defaultSchema,
		".gitignore": ".loremd/\n",
		"log.md":     "# Log\n" + (&Wiki{}).logEntry(time.Now(), "init", name, nil),
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0o644); err != nil {
			return nil, false, err
		}
	}
	w, err = Open(root)
	if err != nil {
		return nil, false, err
	}
	if err := w.RebuildIndex(); err != nil {
		return nil, false, err
	}
	if enclosed(root) {
		if ignored, err = w.ignoredByRepo(); err != nil {
			return nil, false, err
		}
		nested = !ignored
	}
	if !nested {
		if _, err := w.git("init", "-q"); err != nil {
			return nil, false, err
		}
	}
	if err := w.commit(commitMessage("init", name)); err != nil {
		return nil, false, err
	}
	return w, ignored, nil
}

// enclosed reports whether a folder above root is a git repo.
func enclosed(root string) bool {
	for dir := filepath.Dir(root); ; dir = filepath.Dir(dir) {
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			return true
		}
		if dir == filepath.Dir(dir) {
			return false
		}
	}
}

// ignoredByRepo reports whether the enclosing repo ignores the wiki's folder. It
// fails if the repo ignores only some of the wiki's files, which would be lost.
func (w *Wiki) ignoredByRepo() (bool, error) {
	// Not w.git: check-ignore rejects --literal-pathspecs. It exits 1 when nothing is ignored.
	check := func(paths ...string) (string, error) {
		out, err := exec.Command("git", append([]string{"-C", w.Root, "check-ignore", "--"}, paths...)...).Output()
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			if ee.ExitCode() == 1 {
				return "", nil
			}
			return "", fmt.Errorf("git check-ignore: %s", strings.TrimSpace(string(ee.Stderr)))
		}
		return strings.TrimSpace(string(out)), err
	}
	if out, err := check("."); err != nil || out != "" {
		return out != "", err
	}
	out, err := check(ConfigFile, "schema.md", ".gitignore", "log.md", "index.md", PagesDir+"/con-probe.md")
	if err == nil && out != "" {
		err = fmt.Errorf("the enclosing repo ignores some of the wiki's files (%s); ignore the whole folder or none of it", strings.ReplaceAll(out, "\n", ", "))
	}
	return false, err
}

func (w *Wiki) git(args ...string) (string, error) {
	return w.gitWith(nil, "", args...)
}

// gitWith is git with more environment variables and something on stdin.
func (w *Wiki) gitWith(env []string, stdin string, args ...string) (string, error) {
	argv := append([]string{"-C", w.Root}, args...)
	// Paths are literal, so a raw folder or page named with a * never matches another's files.
	// commit takes none, and its hooks would inherit the setting.
	if args[0] != "commit" {
		argv = append([]string{"--literal-pathspecs"}, argv...)
	}
	cmd := exec.Command("git", argv...)
	cmd.Env = append(os.Environ(), env...)
	cmd.Stdin = strings.NewReader(stdin)
	start := time.Now()
	out, err := cmd.Output()
	slog.Debug("exec", "argv", cmd.Args, "dir", cmd.Dir, "exit", cmd.ProcessState.ExitCode(), "took", time.Since(start), "err", err)
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			return "", fmt.Errorf("git %s: %s", args[0], strings.TrimSpace(string(ee.Stderr)))
		}
		return "", fmt.Errorf("git %s: %w", args[0], err)
	}
	return string(out), nil
}

// Schema is what every agent-facing output starts with: the page kinds and schema.md.
func (w *Wiki) Schema() (string, error) {
	rules, err := os.ReadFile(filepath.Join(w.Root, "schema.md"))
	if err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString("# Page kinds\n\nA page's file name is its kind's abbreviation, given in parentheses, then a hyphen and its title.\n\n")
	for _, k := range w.Config.PageKinds {
		fmt.Fprintf(&b, "- %s (%s): %s\n", k.Name, k.Abbreviation, k.Description)
	}
	b.WriteString("\n")
	b.Write(rules)
	return b.String(), nil
}

const defaultConfig = `id = %q

# Page kinds: Karpathy's defaults plus the built-in summary page, which citations point to.
# A page's file name is its kind's abbreviation, a hyphen and its title: ent-Payments.md.
[[kinds]]
name = "entity"
abbreviation = "ent"
description = "A person, team, system, product or other thing the domain is made of."

[[kinds]]
name = "concept"
abbreviation = "con"
description = "An idea, pattern or term used in the domain."

[[kinds]]
name = "comparison"
abbreviation = "cmp"
description = "Two or more entities or concepts set side by side."

[[kinds]]
name = "overview"
abbreviation = "ovr"
description = "A map of an area, pointing to the pages under it."

[[kinds]]
name = "synthesis"
abbreviation = "syn"
description = "A conclusion drawn across several sources or pages."

[[kinds]]
name = "summary"
abbreviation = "sum"
description = "Built in. The one page per source: registers it, summarizes it, and is what other pages cite."

[limits]
# An ingest session reads pending raw files up to this many bytes.
batch_bytes = 150000
# A single raw file larger than this is split at its headings.
split_bytes = 500000
`

const defaultSchema = `# Schema

Rules for writing this wiki's pages. Edit them to suit the domain.

- Every page starts with YAML frontmatter holding its ` + "`kind`" + `, a one-line ` + "`description`" + `, and optionally its ` + "`parent`" + `, the parent page's name, for example ` + "`parent: ent-Payments`" + `.
- A page's name is its file name: its page kind's abbreviation, a hyphen and its title, for example ` + "`ent-Payments.md`" + `. Names are unique across the wiki, ignoring case.
- The heading at the top of a page is its title alone: ` + "`# Payments`" + `.
- A link is a Markdown link to the page's file name that shows its title: ` + "`[Payments](ent-Payments.md)`" + `, or ` + "`[Payments API](<ent-Payments API.md>)`" + ` when the name has spaces.
- Every claim ends with a footnote citing a summary page, as ` + "`[^1]: Source: [RFC 12](<sum-RFC 12.md>), raw/sum-rfc-12/rfc-12.md:90`" + `, or a stated claim. Leave a blank line between footnote definitions. A footnote on a paragraph also covers the list or table directly below it. A summary page needs none.
- Every page is a file directly in ` + "`pages/`" + `, whatever its kind.
`
