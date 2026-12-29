# Configuration

loremd reads two TOML files:

| File | Where | Holds |
|---|---|---|
| [User config](#user-config) | One per machine | Your wiki names, the default wiki, the agent command and approvals |
| [Wiki config](#wiki-config-loremdtoml) | `loremd.toml` at each wiki's root, in git | The wiki's id, page kinds and ingest limits |

loremd ignores keys it doesn't know, so check the spelling of a setting that has no effect.

## User config

The file is `$XDG_CONFIG_HOME/loremd/config.toml` when `XDG_CONFIG_HOME` is set and not empty, and `~/.config/loremd/config.toml` otherwise, on macOS too. A missing file is an empty config.

loremd rewrites the whole file when it saves, which drops comments and unknown keys.

| Key | Type | Meaning | Written by |
|---|---|---|---|
| `default` | string | The wiki to use when `--wiki` and `LOREMD_WIKI` are unset and you aren't inside a wiki. A name from `wikis`; a value that isn't one is read as a path. | `loremd wiki default`, `loremd init --default`; cleared by `loremd wiki remove` of that wiki |
| `wikis` | table of string to string | Each wiki's name and the path to its root on this machine. `--wiki` and `LOREMD_WIKI` take a name or a path. | `loremd init`, `loremd wiki add`, `loremd wiki remove` |
| `agent.command` | string | A shell command that reads its instructions on stdin, run when a task needs an LLM. It starts outside the wiki, with the wiki's path in `$LOREMD_WIKI`. | You, by hand, or the prompt loremd shows the first time a command in a terminal needs an agent |
| `approvals` | array of tables | The sources you let run on this machine ([ADR 0008](adr/0008-command-and-file-sources-need-approval.md)). | The approval prompt of `loremd add` and `loremd pull` |

### `approvals`

**loremd writes these entries when you approve a source at a terminal. Don't write them by hand.** To withdraw an approval, delete its `[[approvals]]` entry.

| Field | Type | Meaning |
|---|---|---|
| `wiki` | string | The `id` in the wiki's `loremd.toml`. An approval holds for that wiki only. |
| `connector` | string | The source kind, such as `command`, `file`, `git`, `url` or `graphify`. |
| `target_sha256` | string | SHA-256, in hex, of the source kind, a zero byte and the approved scope: the source's target, or for `url` its host (with the port, if not the default one). This is what loremd matches. |
| `target` | string | The approved scope in readable form. It's for you and is never matched. |
| `approved` | datetime | When you approved it, in UTC. |

### Example

```toml
default = "work"

[wikis]
work = "/home/sam/wiki"
project = "/home/sam/code/shop/docs/wiki"

[agent]
command = 'claude -p --permission-mode acceptEdits --allowedTools "Bash(loremd *)" --add-dir "$LOREMD_WIKI"'

[[approvals]]
wiki = "3f9a1c0e5b7d42a8916e4c2d8a0b7f13"
connector = "command"
target_sha256 = "c657c4ee20cf5baf2e15dbc8196d9de398f056f7590413f9aaf08c42af7fa820"
target = "gh issue list"
approved = 2026-12-29T16:30:00Z
```

## Wiki config: `loremd.toml`

`loremd init` writes this file, and its presence makes a folder a wiki. It's yours to edit; run `loremd commit` afterwards. The rest of the schema, the rules in plain language, is in `schema.md` beside it.

| Key | Type | Default | Meaning |
|---|---|---|---|
| `id` | string | 32 random hex characters, set by `loremd init` | Ties approvals to this wiki. Without one, no source that needs approval can be approved or run. Changing it voids earlier approvals. |
| `kinds` | array of tables | The six kinds in the [example](#example-1), written by `loremd init` | The page kinds. |
| `limits.batch_bytes` | integer | `150000` | An ingest session takes pending raw files up to this many bytes. A larger file gets a session to itself. |
| `limits.split_bytes` | integer | `500000` | A raw file larger than this is ingested one part per session. Parts are at most this size, cut at headings where possible. |

A limit that's missing, zero or negative means the default.

### `kinds`

A file with no `kinds` doesn't load, so these have no built-in default.

| Field | Type | Default | Meaning |
|---|---|---|---|
| `name` | string | none | The kind, as a page's `kind` frontmatter gives it. |
| `abbreviation` | string | none, required | Starts the file name of each page of this kind: `ent` gives `ent-Payments.md`. |
| `description` | string | empty | One line saying what the kind is for. The agent reads it. |

loremd refuses to open a wiki unless:

- there is a kind named `summary`, the built-in kind that registers sources and that citations point to
- every kind has an `abbreviation`
- no abbreviation contains `-` or any of `/ \ : [ ] # ^ | < > ?`
- no abbreviation starts with a dot, starts or ends with a space, or is blank

It doesn't check that names or abbreviations are unique. Keep them unique yourself.

Changing an abbreviation doesn't rename the pages that already use it.

### Example

This is what `loremd init` writes, with its own `id`:

```toml
id = "3f9a1c0e5b7d42a8916e4c2d8a0b7f13"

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
```
