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
	"strings"
	"time"

	"github.com/BurntSushi/toml"
)

// ConfigFile marks a directory as a wiki and holds what the CLI reads of its schema.
const ConfigFile = "loremd.toml"

// PageKind is what a page is, with a one-line description.
type PageKind struct {
	Name        string `toml:"name"`
	Description string `toml:"description"`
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

// Open loads the wiki rooted at dir. A directory is a wiki when it holds loremd.toml.
func Open(dir string) (*Wiki, error) {
	root, err := filepath.Abs(dir)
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
	return w, nil
}

// Init starts a wiki in dir, committing whatever dir already holds along with
// the new schema, index and log. A wiki is its own git repo, so dir must not be one.
// If any step fails, Init removes what it created so it can be retried.
func Init(dir, name string) (_ *Wiki, err error) {
	root, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(filepath.Join(root, ConfigFile)); err == nil {
		return nil, fmt.Errorf("%s is already a wiki", root)
	}
	if _, err := os.Stat(filepath.Join(root, ".git")); err == nil {
		return nil, fmt.Errorf("%s is already a git repo; a wiki needs a repo of its own", root)
	}
	// Init writes these, and removes them if it fails, so it must never find them already there.
	created := []string{".git", ConfigFile, "schema.md", ".gitignore", "log.md", "index.md"}
	for _, f := range created[1:] {
		if _, err := os.Stat(filepath.Join(root, f)); err == nil {
			return nil, fmt.Errorf("%s already has a %s; move it aside first", root, f)
		}
	}
	id := make([]byte, 16)
	if _, err := rand.Read(id); err != nil {
		return nil, err
	}
	_, statErr := os.Stat(root)
	createdRoot := errors.Is(statErr, fs.ErrNotExist)
	if err := os.MkdirAll(root, 0o755); err != nil {
		return nil, err
	}
	defer func() {
		if err == nil {
			return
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
		"log.md":     "# Log\n" + logEntry(time.Now(), "init", name, nil),
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0o644); err != nil {
			return nil, err
		}
	}
	w, err := Open(root)
	if err != nil {
		return nil, err
	}
	if err := w.RebuildIndex(); err != nil {
		return nil, err
	}
	if _, err := w.git("init", "-q"); err != nil {
		return nil, err
	}
	if _, err := w.git("add", "--all"); err != nil {
		return nil, err
	}
	if _, err := w.git("commit", "-q", "-m", commitMessage("init", name)); err != nil {
		return nil, err
	}
	return w, nil
}

func (w *Wiki) git(args ...string) (string, error) {
	// Paths are literal, so a raw folder or page named with a * never matches another's files.
	cmd := exec.Command("git", append([]string{"--literal-pathspecs", "-C", w.Root}, args...)...)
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
	b.WriteString("# Page kinds\n\n")
	for _, k := range w.Config.PageKinds {
		fmt.Fprintf(&b, "- %s: %s\n", k.Name, k.Description)
	}
	b.WriteString("\n")
	b.Write(rules)
	return b.String(), nil
}

const defaultConfig = `id = %q

# Page kinds: Karpathy's defaults plus the built-in summary page, which citations point to.
[[kinds]]
name = "entity"
description = "A person, team, system, product or other thing the domain is made of."

[[kinds]]
name = "concept"
description = "An idea, pattern or term used in the domain."

[[kinds]]
name = "comparison"
description = "Two or more entities or concepts set side by side."

[[kinds]]
name = "overview"
description = "A map of an area, pointing to the pages under it."

[[kinds]]
name = "synthesis"
description = "A conclusion drawn across several sources or pages."

[[kinds]]
name = "summary"
description = "Built in. The one page per source: registers it, summarizes it, and is what other pages cite."

[limits]
# An ingest session reads pending raw files up to this many bytes.
batch_bytes = 150000
# A single raw file larger than this is split at its headings.
split_bytes = 500000
`

const defaultSchema = `# Schema

Rules for writing this wiki's pages. Edit them to suit the domain.

- Every page starts with YAML frontmatter holding its ` + "`kind`" + `, a one-line ` + "`description`" + `, and optionally its ` + "`parent`" + ` as a wikilink, for example ` + "`parent: \"[[Payments]]\"`" + `.
- A page's name is its filename. Names are unique across the wiki, ignoring case.
- Link pages with name-based wikilinks: ` + "`[[Page name]]`" + `.
- Every claim ends with a footnote citing a summary page or a stated claim. A footnote on a paragraph also covers the list or table directly below it. A summary page needs none.
- New pages go in a folder named after their kind.
`
