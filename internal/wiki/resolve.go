package wiki

import (
	"errors"
	"os"
	"path/filepath"
)

// Resolve finds the wiki to act on: the --wiki flag, then LOREMD_WIKI, then the
// wiki containing the current directory, then the default wiki (architecture decision 4).
func Resolve(flag string) (*Wiki, error) {
	uc, err := LoadUserConfig()
	if err != nil {
		return nil, err
	}
	for _, ref := range []string{flag, os.Getenv("LOREMD_WIKI")} {
		if ref != "" {
			return uc.Open(ref)
		}
	}
	dir, err := os.Getwd()
	if err != nil {
		return nil, err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, ConfigFile)); err == nil {
			return Open(dir)
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	if uc.Default != "" {
		return uc.Open(uc.Default)
	}
	return nil, ErrNoWiki
}

// ErrNoWiki means no step of the resolution order found a wiki.
var ErrNoWiki = errors.New("no wiki found: pass --wiki, set LOREMD_WIKI, run from inside a wiki, or set a default with `loremd wiki default`")

// Open opens a wiki by name, or by path when no wiki has that name.
func (c *UserConfig) Open(ref string) (*Wiki, error) {
	if path, ok := c.Wikis[ref]; ok {
		return Open(path)
	}
	return Open(ref)
}
