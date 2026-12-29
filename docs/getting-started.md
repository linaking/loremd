# Getting started

Install loremd, start a wiki, ingest one source and ask a question about it. The example source is Karpathy's [LLM Wiki gist](https://gist.github.com/karpathy/442a6bf555914893e9891c11519de94f), a public git repo with one file.

You need:

- Linux or macOS. On Windows, use WSL.
- git, with your name and email set (`git config --global user.name` and `user.email`). Every change to a wiki is a commit.
- [Claude Code](https://code.claude.com/docs/en/setup), signed in. It does the reading and writing.

## 1. Install loremd

Download the binary for your machine into `~/.local/bin`:

```sh
os=$(uname -s | tr '[:upper:]' '[:lower:]')
arch=$(uname -m | sed 's/x86_64/amd64/; s/aarch64/arm64/')
mkdir -p ~/.local/bin
curl -fsSL "https://github.com/linaking/loremd/releases/latest/download/loremd_${os}_${arch}.tar.gz" | tar -xz -C ~/.local/bin loremd
```

Or, with Go 1.27 or later:

```sh
go install github.com/linaking/loremd/v2@latest
```

Check that `loremd --version` prints the version you installed. If the command isn't found, add `~/.local/bin` to your PATH (or `$(go env GOPATH)/bin`, after `go install`).

Then teach Claude Code to use it. Install the plugin from inside Claude Code:

```
/plugin marketplace add linaking/loremd
/plugin install loremd@loremd
```

The plugin follows the `main` branch, so its skill can be newer than your binary until the next release. If you don't use plugins, install the skill that ships in your binary instead. It goes in `~/.claude/skills`, and running the command again after an upgrade replaces it:

```sh
loremd skill install
```

## 2. Start a wiki

```sh
loremd init ~/wiki --name wiki --default
```

Give it a new directory. `--default` makes it the one loremd uses from any directory where you don't name another.

Where the directory is decides which git repo tracks the wiki:

- **Outside any repo**, the wiki is a git repo of its own.
- **Inside a project's repo**, such as `loremd init docs/wiki`, the project tracks it. Wiki commits land on the branch you have checked out and run the project's commit hooks. loremd stages and commits only the wiki folder (a hook may add more), and won't commit while a merge or cherry-pick is in progress.
- **In a folder the project ignores**, the wiki is a repo of its own, and the project doesn't track it. To have the project track it later, delete the wiki's `.git` before you stop ignoring the folder, which loses the wiki's local history. Otherwise the project records only a gitlink, not the files.

Two files in it are yours to edit whenever you like: `loremd.toml` holds the page kinds and their abbreviations, and `schema.md` holds the rules the LLM follows, in plain language. The defaults are fine to start with. Run `loremd commit` after you edit anything by hand. [Configuration](configuration.md#wiki-config-loremdtoml) lists every key in `loremd.toml`.

## 3. Add a source

```sh
loremd add git https://gist.github.com/karpathy/442a6bf555914893e9891c11519de94f.git --once --name "LLM Wiki gist"
```

It asks whether the source describes a proposed change (no), shows the files it would pull, and asks you to confirm. `--once` pulls it a single time. To follow a source, pass an interval instead, such as `--every 4w`.

For a folder in a repo, put `//` before its path: `https://github.com/<owner>/<repo>.git//docs`. The path can be a glob with `**` and `{a,b}`, such as `//docs/{dev,operator}/**/*.md`, to pull only some files. A folder named without a wildcard is taken whole, so `//docs/{dev,operator}` pulls both folders.

If the repo is already checked out on your machine, use its path instead of a URL:

```sh
loremd add git '~/code/foo//docs/**/*.md' --every 1w                       # the files on disk
loremd add git '~/code/foo//docs/**/*.md' --every 1w --track               # origin's main
loremd add git '~/code/foo//docs/**/*.md' --every 1w --track --branch dev  # origin's dev
```

You don't have to type a local path. Run `loremd add git` or `loremd add file` and leave the target empty to browse instead: Space marks several files and folders, and Enter picks them.

In a terminal, `add` asks for a branch to track if you don't pass `--track`. Without one, loremd reads the files as they are, uncommitted edits included, except those git ignores, and never contacts the remote. With it, each pull fetches the branch into a ref of loremd's own (`refs/loremd/<branch>`), so your branches, files and `origin/*` stay as they are. The target is stored as `~/code/foo#dev//docs/**/*.md`; use that form with `loremd sources edit --target`. You approve a local checkout once on each machine.

The source's summary page is `sum-LLM Wiki gist.md`: every page's file name starts with its page kind's abbreviation, here `sum` for summary, while its heading and the links to it show the title alone. `--name` sets the title. If the name is taken, `add` asks for another. Commands that take a source want the full name, as `loremd sources` lists it: `loremd pull "sum-LLM Wiki gist"`.

For docs with no git or markdown source, add a web page:

```sh
loremd add url https://docs.yugabyte.com/stable/architecture/ --every 4w
```

A pull keeps a markdown or plain text response as is, uses a markdown version the page advertises on its own host, and otherwise converts the page's `<main>` or `<article>`. You approve each host once on each machine, at a terminal, and nothing is requested before that. A page behind a login or built by JavaScript needs a connector instead.

A site's [llms.txt](https://llmstxt.org/) can be added as an index of its docs:

```sh
loremd add url https://docs.yugabyte.com/llms.txt --index --every 4w
```

It's pulled on its schedule but never ingested. When the wiki can't answer a question, the agent follows the index's links with `loremd fetch`, gives you the page that covers it, and asks whether to ingest it.

Run `loremd connectors` to see the other source kinds.

## 4. Ingest it

You can also skip `add` for something you already have as text: save the file or folder directly in `~/wiki/raw/`. The next `loremd ingest` moves it into a source of its own, named after it, and commits it. A folder becomes one source. Only UTF-8 text is accepted, dotfiles and ignored files stay where they are, and loremd never pulls such a source.

Start `claude` in any directory and ask:

> Ingest what's pending in my wiki.

It writes a summary page for the source and pages for what the source says, each claim with a citation, then commits. This takes a few minutes. Claude Code asks before it edits files outside the directory you started it in; allow it for the wiki.

A large backlog takes several batches. Claude shows you the plan (`loremd ingest --plan`), asks which one to start with, and ingests that one.

`git -C ~/wiki show` is what it wrote. To read the wiki, run `loremd` on its own: it opens an app with the pages, and the cited raw lines beside each claim. Press `?` for its keys. The wiki also opens as a vault in Obsidian.

## 5. Ask a question

> According to my wiki, what are the three layers of an LLM wiki?

The answer cites the summary page each claim came from. If the wiki doesn't know, it says so. When an answer is worth keeping, ask Claude to file it as a page.

## Without opening Claude Code

loremd can run Claude Code for you. The first time a command needs it, loremd shows the command it would use, asks you to confirm, and saves it to `~/.config/loremd/config.toml`:

```toml
[agent]
command = 'claude -p --permission-mode acceptEdits --allowedTools "Bash(loremd *)" --add-dir "$LOREMD_WIKI"'
```

Then steps 4 and 5 are:

```sh
loremd ingest
loremd query "What are the three layers of an LLM wiki?"
```

Each `loremd ingest` takes one batch. `loremd ingest --plan` lists what's pending, and `--from` starts somewhere other than the front.

To use another agent or other flags, edit that command. It can be any shell command that reads its instructions on stdin. [Configuration](configuration.md#user-config) lists everything else in that file.

Some connectors reach their source through an MCP server, which only the agent can call. In a terminal, `loremd pull` and `loremd add` run the agent for those too. It must be allowed to use the source's MCP tools: add them to `--allowedTools`, such as `--allowedTools "Bash(loremd *)" "mcp__docs__search"`, or allow them in Claude Code's own settings. If it can't finish a source, loremd names the tools the source needs, and the source stays due.

## From here

| To | Ask Claude, or run |
|---|---|
| Bring the wiki up to date | `loremd pull --due`, then `loremd ingest` |
| Record something you know that isn't written down | `loremd state "<what you know>"` |
| See, change or remove sources | `loremd sources`, `loremd sources edit`, `loremd sources remove` |
| Rename a page or source | `loremd rename <page name> "<new title>"` |
| Check citations and links | `loremd lint`, or `loremd lint --llm` to look for contradictions too |
| See open todos | `loremd todo` |

`rename` takes a page's name, such as `ent-Payments`, and its new title. It updates links, `parent` fields and citations, moves a source's raw folder without pulling again, and commits once. Commit your own edits first: it refuses to run while there are any.

At a terminal, loremd asks for whatever you leave out. `add`, `pull`, `rename`, `sources edit` and `sources remove` open the terminal app to do it. The keys are shown on screen: `shift+tab` goes back in `add`, and `/` filters a list. Set `ACCESSIBLE=1` for plain-text prompts that work with a screen reader; those can't go back, and take a claim as one line.

A source that runs a command or copies local files runs only after you approve it in a terminal. Claude can add one, but only you can approve it.
