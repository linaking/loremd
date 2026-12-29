<div align="center">

# loremd

**A wiki of your domain, written by an LLM, where every answer shows where it came from.**

[![CI](https://github.com/linaking/loremd/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/linaking/loremd/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/linaking/loremd)](https://github.com/linaking/loremd/releases/latest)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue)](LICENSE)

[Get started](docs/getting-started.md) · [Features](#what-you-can-do) · [How it works](#how-it-works) · [Docs](#docs)

</div>

## Why

What you need to know is spread out: a design doc from last spring, a README two repos over, a ticket, a chat thread, and the memory of someone who just changed teams. All of it keeps changing.

An LLM can read all of that and give you a fluent answer. But you can't tell which parts are real, which were only ever proposed, or where it quietly blended two sources that disagree. Next month the answer is out of date, and checking it again means paying to re-read everything.

loremd keeps a wiki of your domain that the LLM writes and keeps current, and holds it to rules an LLM won't follow on its own:

| | |
|---|---|
| **Every answer is checkable** | Each claim cites its source: the document or the person it came from. |
| **Plans aren't facts** | A proposal stays marked as proposed until you say it shipped. |
| **Disagreements surface** | When sources conflict and nothing settles it, loremd tells you. It doesn't invent a version where both are true. |
| **Staying current is cheap** | One command pulls whatever changed. Unchanged content is skipped and costs nothing. |
| **Just markdown in git** | Reads well on GitHub and in Obsidian, works in any editor, and outlives the tool. |

## Quick start

For Linux and macOS (on Windows, use WSL). You need git and [Claude Code](https://code.claude.com/docs/en/setup). With Go 1.27 or later:

```sh
go install github.com/linaking/loremd/v2@latest
loremd skill install                        # teach Claude Code to use it
loremd init ~/wiki --name wiki --default    # start a wiki
loremd add git https://gist.github.com/karpathy/442a6bf555914893e9891c11519de94f.git --once --name "LLM Wiki gist"
loremd ingest                               # turn the source into pages
loremd query "What are the three layers of an LLM wiki?"
```

No Go, or prefer the Claude Code plugin? [Getting started](docs/getting-started.md) has the binary download and walks through each step.

## What you can do

### Bring knowledge in

- **Add a source** by describing it, such as a folder of docs in a git repo or in your own checkout of one, a command's output, a local file, or a project's Graphify report. You see exactly what it would pull in before you confirm. Follow it on an interval, or pull it once. A command, local-file, local-checkout or Graphify source runs only after you approve it on that machine, so a teammate's change or the agent can't run something you haven't seen.
- **Keep current** with one request. It pulls whatever is due from every source. A source that fails is reported by name and retried next time, without stopping the rest.
- **Drop a file in.** Save a text file or folder in the wiki's `raw/`, and `loremd ingest` makes it a source, with no `add` or approval.
- **Ingest.** The LLM turns new material into pages, in bounded sessions so even a large backlog doesn't overflow its context. `loremd ingest --plan` lists the sessions ahead, and `--from` picks where to start. Each source gets one summary page that the other pages cite. Each session lands as one git commit, so you review changes the way you review code.
- **State what you know.** When there's no written source, record it as your own claim, with your name and the date, and mark it uncertain if it is.
- **Track planned change.** Mark a source as proposed, such as an RFC, and its claims stay separate from what exists until you mark it shipped.

### Get answers out

- **Query** the wiki and get an answer that cites its pages. If the wiki can't answer, it says so, and with a site's `llms.txt` added as an index it can point you to the page to ingest. If the answer is good, file it back as a new page.

### Keep it in shape

- **Lint.** Find uncited claims, broken links and orphan pages without an LLM, and have the LLM check for contradictions and stale claims.
- **Shape it to your domain.** Each wiki defines its own page kinds and its own rules in plain language. Pages form a hierarchy that doesn't depend on folders, so reorganizing never moves a file or breaks a link.
- **Keep todos** on the pages they relate to, and list them across the whole wiki.

## How it works

```mermaid
flowchart LR
    S["Your sources<br>git · files · web · commands"] -->|pull| R["Raw copies<br>never edited"]
    R -->|ingest| P["Wiki pages<br>cited markdown"]
    P -->|query| A["Answers<br>that show their sources"]
    A -.->|file back| P
    P -->|lint| P
```

loremd implements Andrej Karpathy's [LLM Wiki](https://gist.github.com/karpathy/442a6bf555914893e9891c11519de94f) pattern and uses his terms. Instead of re-reading raw documents for every question, the LLM builds and maintains a persistent wiki that compounds over time.

| Layer | What it is |
|---|---|
| Raw sources | Copies of your documents, which the LLM reads but never edits |
| Pages | The wiki the LLM writes |
| Schema | How the wiki is organized |

Ingest turns sources into pages, query asks questions against the wiki, and lint keeps it healthy. loremd adds what the pattern leaves open: traceable citations, cheap refresh from sources you follow, honesty about evidence, and a real command line.

## Principles

- **No LLM where none is needed.** Anything that can be done deterministically is, so the same inputs give the same result. The LLM is used for what genuinely needs judgment: ingesting, answering and reviewing.
- **Two ways in.** Do everything from the command line or by asking your AI agent. When the agent does something that doesn't need an LLM, it runs the same command you would, so both paths give the same result.
- **Works from anywhere.** Every action works from any directory, against any of your wikis. A wiki's rules travel with it, so they apply wherever the work runs, even where an agent instruction file in the wiki's folder wouldn't load.
- **A pleasant command line.** Interactive prompts, pickers, previews and readable output, and every command also runs non-interactively for scripts and agents.
- **Fetched content is data.** Nothing pulled from a source is ever treated as instructions.
- **Collaboration happens through git.** Anyone can add sources or state claims. Pull requests and repo permissions decide what gets in.

## Under the hood

- **A wiki is a folder in git:** the raw sources, the pages and the schema, as its own repo or inside your project's. There's no database, and nothing about the wiki lives outside that folder.
- **The CLI is a single Go binary.**
- **Sources are fetched by connectors.** git, command output, local files, web pages and Graphify reports are built in. A new kind of source is a separate executable that speaks a small JSON protocol, written in any language, including sources reached through an MCP server. You can keep a connector private without forking loremd. See [Writing a connector](docs/connectors.md).
- **The agent is Claude Code.** Install the `loremd` plugin (`/plugin marketplace add linaking/loremd`, then `/plugin install loremd@loremd`) or run `loremd skill install`, then ask it from any directory. The plugin follows `main`, not the latest release. See [Getting started](docs/getting-started.md#1-install-loremd). Or let the CLI run it: in a terminal, loremd offers to the first time a command needs it, or set `agent.command` in your user config, as `loremd ingest --help` shows. The design isn't tied to it, so other agents can follow.

## Docs

| Read | For |
|---|---|
| [Getting started](docs/getting-started.md) | Install, start a wiki, ask it a question |
| [Configuration](docs/configuration.md) | Every key in the user config and `loremd.toml` |
| [Writing a connector](docs/connectors.md) | Adding a new kind of source |
| [Product](docs/product.md) | What loremd must do |
| [Architecture](docs/architecture.md) | How it's built |
| [Decision records](docs/adr/) | Why key design decisions were made |

## Contributing

See [`CONTRIBUTING.md`](CONTRIBUTING.md). When reporting a bug, run the failing command again with `--debug` and attach what it writes to stderr: the wiki it used and every command it ran. Check it for secrets first, since a command you configured is logged as written. Report security issues as [`SECURITY.md`](SECURITY.md) describes.

## License

MIT. See [LICENSE](LICENSE).
