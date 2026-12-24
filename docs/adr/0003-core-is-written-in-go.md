# The core is written in Go

loremd's CLI is a first-class interface: interactive prompts, pickers, previews and styled output, and every command also runs non-interactively for scripts and the agent. Go has the libraries that set that bar (Charmbracelet's Bubble Tea, Huh and Lip Gloss), and it builds one static binary that installs anywhere with no runtime, including inside containers.

The language is hard to change once the core exists, so we chose it for the two things the CLI must do well: feel good to use, and be trivial to install.

## Considered Options

- **Python or TypeScript.** Both have good terminal libraries (Rich and Textual; Ink), but every user then needs the right interpreter and package setup before loremd runs. That's friction on every machine and container a wiki is used from.
- **Rust.** It also builds a single static binary. Its terminal libraries are lower-level for prompts and forms, and the core's work (files, git, subprocesses, JSON) gains little from Rust's stronger guarantees.

## Consequences

- Contributors to the core need Go. Connector authors don't: connectors are separate executables in any language ([ADR 0001](0001-connectors-are-executables.md)).
- Releases are per-platform binaries, plus `go install`.
- The Charm libraries are v2, at the `charm.land` module paths: `charm.land/huh/v2`, `charm.land/bubbletea/v2`, `charm.land/lipgloss/v2`. A plain `go get github.com/charmbracelet/huh` still resolves to v1, whose bubbletea `init()` queries the terminal's background color (OSC 11) on every start and swallows keys typed at a terminal that doesn't answer. v2 doesn't query. Huh v2's spinner still blocks on `lipgloss.HasDarkBackground`, so handle that before adding one.
- YAML is `go.yaml.in/yaml/v4`; `gopkg.in/yaml.v3` is archived.
- Markdown is rendered with `charm.land/glamour/v2`. It decodes HTML entities into control characters and doesn't parse footnotes, so `renderMarkdown` hides every `&` from it and rewrites footnotes first. Its style keeps to the 16 ANSI colors.
