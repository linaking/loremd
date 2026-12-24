# loremd

**A wiki of your domain, written by an LLM, where every answer shows where it came from.**

What you need to know is spread out: a design doc from last spring, a README two repos over, a ticket, a chat thread, and the memory of someone who just changed teams. And it keeps changing.

An LLM can read all of that and give you a fluent answer. But you can't tell which parts are real, which describe something that was only ever proposed, or where it quietly blended two sources that disagree. Next month the answer is out of date, and checking it again means paying for the LLM to re-read everything.

loremd keeps a wiki of your domain that the LLM writes and keeps current, with the discipline an LLM doesn't have on its own:

- **Every answer is checkable.** Each claim cites its source, so you can follow any sentence back to the document or the person it came from.
- **Plans aren't written as facts.** A proposal stays marked as proposed until you say it shipped.
- **Disagreements come out into the open.** When sources conflict and nothing settles it, loremd tells you instead of inventing a version where both are true.
- **Staying current is cheap.** One command pulls whatever changed. Content that hasn't changed is skipped and costs nothing.
- **It's just markdown in git.** It reads well on GitHub and in Obsidian, works in any editor, and outlives the tool.

> **Status:** v1, for Linux and macOS. [Get started](docs/getting-started.md): install loremd, start a wiki, and ask it a question.

## Built on Karpathy's LLM Wiki

loremd implements Andrej Karpathy's [LLM Wiki](https://gist.github.com/karpathy/442a6bf555914893e9891c11519de94f) pattern and uses his terms. His idea: instead of having an LLM re-read raw documents every time you ask a question, have it build and maintain a persistent wiki that compounds over time.

The pattern has three layers:
- **raw sources**: copies of your documents, which the LLM reads but never edits;
- **pages**: the wiki the LLM writes;
- **a schema**: how the wiki is organized.

It has three operations:
- **ingest**: turn sources into pages;
- **query**: ask questions against the wiki;
- **lint**: keep it healthy.

loremd adds what the pattern leaves open: traceable citations, cheap refresh from sources you follow, honesty about evidence, and a real command line.

## What you can do

- **Add a source** by describing it, such as a folder of docs in a git repo or in your own checkout of one, a command's output, a local file, or a project's Graphify report. You see exactly what it would pull in before you confirm. Follow it on an interval, or pull it once. A command, local-file, local-checkout or Graphify source runs only after you approve it on that machine, so a teammate's change or the agent can't run something you haven't seen.
- **Keep current** with one request. It pulls whatever is due from every source. A source that fails is reported by name and retried next time, without stopping the rest.
- **Ingest.** The LLM turns new material into pages, in bounded sessions so even a large backlog doesn't overflow its context. Each source gets one summary page that the other pages cite. Each session lands as one git commit, so you review changes the way you review code.
- **Query** the wiki and get an answer that cites its pages. If the wiki can't answer, it says so, and with a site's `llms.txt` added as an index it can point you to the page to ingest. If the answer is good, file it back as a new page.
- **State what you know.** When there's no written source, record it as your own claim, with your name and the date, and mark it uncertain if it is.
- **Track planned change.** Mark a source as proposed, such as an RFC, and its claims stay separate from what exists until you mark it shipped.
- **Lint.** Find uncited claims, broken links and orphan pages without an LLM, and have the LLM check for contradictions and stale claims.
- **Shape it to your domain.** Each wiki defines its own page kinds and its own rules in plain language. Pages form a hierarchy that doesn't depend on folders, so reorganizing never moves a file or breaks a link.
- **Keep todos** on the pages they relate to, and list them across the whole wiki.

## Principles

- **No LLM where none is needed.** Anything that can be done deterministically is, so the same inputs give the same result. The LLM is used for what genuinely needs judgment: ingesting, answering and reviewing.
- **Two ways in.** Do everything from the command line or by asking your AI agent. When the agent does something that doesn't need an LLM, it runs the same command you would, so both paths give the same result.
- **Works from anywhere.** Every action works from any directory, against any of your wikis. A wiki's rules travel with it, so they apply wherever the work runs. They don't sit in an agent instruction file that only loads inside the wiki's folder.
- **A pleasant command line.** Interactive prompts, pickers, previews and readable output, and every command also runs non-interactively for scripts and agents.
- **Fetched content is data.** Nothing pulled from a source is ever treated as instructions.
- **Collaboration happens through git.** Anyone can add sources or state claims. Pull requests and repo permissions decide what gets in.

## Under the hood

- **A wiki is a git repo:** the raw sources, the pages and the schema. There's no database, and nothing about the wiki lives outside it.
- **The CLI is a single Go binary.**
- **Sources are fetched by connectors.** git, command output, local files, web pages and Graphify reports are built in. A new kind of source is a separate executable that speaks a small JSON protocol, written in any language, including sources reached through an MCP server. Private connectors stay private: there's nothing to fork. See [Writing a connector](docs/connectors.md).
- **The agent is Claude Code in v1.** Install the `loremd` plugin (`/plugin marketplace add linaking/loremd`, then `/plugin install loremd@loremd`) or run `loremd skill install`, then ask it from any directory. The plugin follows `main`, not the latest release. See [Getting started](docs/getting-started.md#1-install-loremd). Or let the CLI run it: in a terminal, loremd offers to the first time a command needs it, or set `agent.command` in your user config, as `loremd ingest --help` shows. The design isn't tied to it, so other agents can follow.

What loremd must do is in [`docs/product.md`](docs/product.md), and how it's built is in [`docs/architecture.md`](docs/architecture.md). The reasoning behind key design decisions is in [`docs/adr/`](docs/adr/).

## Contributing

See [`CONTRIBUTING.md`](CONTRIBUTING.md). When reporting a bug, run the failing command again with `--debug` and attach what it writes to stderr: the wiki it used and every command it ran. Check it for secrets first, since a command you configured is logged as written. Report security issues as [`SECURITY.md`](SECURITY.md) describes.

## License

MIT. See [LICENSE](LICENSE).
