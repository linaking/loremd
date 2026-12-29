package wiki

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/BurntSushi/toml"
)

// UserConfig is the per-machine config: wiki names, the default wiki, the agent command and approvals.
// A wiki never stores its own path, so the same wiki can be mounted at
// different paths on different machines (architecture decision 4).
type UserConfig struct {
	Default string            `toml:"default,omitempty"`
	Wikis   map[string]string `toml:"wikis"`
	Agent   struct {
		// Command is a shell command that reads its instructions on stdin. Having one turns on run mode (ADR 0004).
		Command string `toml:"command,omitempty"`
	} `toml:"agent,omitempty"`
	// Approvals are the sources a person let run on this machine.
	Approvals []Approval `toml:"approvals,omitempty"`
}

// UserConfigPath is $XDG_CONFIG_HOME/loremd/config.toml, else ~/.config/loremd/config.toml.
// os.UserConfigDir is not used because on macOS it points outside ~/.config.
func UserConfigPath() (string, error) {
	if dir := os.Getenv("XDG_CONFIG_HOME"); dir != "" {
		return filepath.Join(dir, "loremd", "config.toml"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config", "loremd", "config.toml"), nil
}

// LoadUserConfig reads the user config; a missing file is an empty config.
func LoadUserConfig() (*UserConfig, error) {
	c := &UserConfig{Wikis: map[string]string{}}
	path, err := UserConfigPath()
	if err != nil {
		return nil, err
	}
	if _, err := toml.DecodeFile(path, c); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("reading %s: %w", path, err)
	}
	if c.Wikis == nil {
		c.Wikis = map[string]string{}
	}
	return c, nil
}

// Save writes the user config.
func (c *UserConfig) Save() error {
	path, err := UserConfigPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	if err := toml.NewEncoder(f).Encode(c); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// AddWiki names the wiki at path, which must be a wiki.
func (c *UserConfig) AddWiki(name, path string) error {
	if name == "" {
		return errors.New("a wiki name can't be empty")
	}
	if _, ok := c.Wikis[name]; ok {
		return fmt.Errorf("a wiki named %q already exists", name)
	}
	w, err := Open(path)
	if err != nil {
		return err
	}
	c.Wikis[name] = w.Root
	return nil
}

// RemoveWiki forgets a wiki's name, leaving its files alone.
func (c *UserConfig) RemoveWiki(name string) error {
	if _, ok := c.Wikis[name]; !ok {
		return fmt.Errorf("no wiki named %q", name)
	}
	delete(c.Wikis, name)
	if c.Default == name {
		c.Default = ""
	}
	return nil
}

// SetDefault makes a named wiki the default.
func (c *UserConfig) SetDefault(name string) error {
	if _, ok := c.Wikis[name]; !ok {
		return fmt.Errorf("no wiki named %q; name it first with `loremd wiki add`", name)
	}
	c.Default = name
	return nil
}
