# loremd product

What loremd must do and for whom. How it's built is in [`architecture.md`](architecture.md), and every decision there traces back to an action or principle here. Terms in **bold** at first use are defined in [`GLOSSARY.md`](../GLOSSARY.md).

loremd keeps an LLM-written wiki of a domain, built from raw sources spread across many systems, where every answer can be checked against its source. It pairs a plain-markdown wiki with a polished command-line tool and a thin layer for the **agent**. The agent is used only where judgment is needed.

## The problem

Knowledge about a domain is scattered across wikis, repos, tickets, chat and people's heads, and it changes all the time. An LLM can turn it into readable pages. Out of the box, though:

- answers can't be traced to a source;
- planned work gets written up as if it were already built;
- conflicting sources get quietly blended into one story;
- keeping pages current means re-reading everything, which costs tokens and gives different results each run;
- the rules that keep a wiki consistent live in agent instruction files, which only load when a session starts in the right directory.

## Built on Karpathy's LLM Wiki

loremd is an implementation of Andrej Karpathy's **LLM Wiki** pattern (https://gist.github.com/karpathy/442a6bf555914893e9891c11519de94f). This is core to what loremd is, not background:

- **Its structure is Karpathy's.** There are three layers: **raw sources**, the wiki's **pages**, and the **schema**. There are three operations: **ingest**, **query** and **lint**. There are two special files: `index.md` and `log.md`.
- **Its vocabulary is Karpathy's.** loremd uses his terms wherever his pattern covers a behavior. It coins a new term only for a behavior the pattern doesn't capture, such as followed sources or stated claims. The glossary marks which terms are new.
- **It credits him.** The README names the pattern, links the gist, and says loremd implements it.

What loremd adds to the pattern: traceable citations, cheap refresh from followed sources, honesty about evidence, and a real CLI.

One deliberate difference: Karpathy keeps the schema in an agent instruction file (CLAUDE.md or AGENTS.md). loremd keeps it in the wiki and delivers it through the CLI, because instruction files only load inside the wiki's directory (principle 8).

## Users

- **A domain owner** keeps a wiki for their own work and queries it every day.
- **A contributor** adds sources, ingests, or states claims in a wiki someone else started, for example a team's project wiki.
- **A new user** has their own domain and sources. They must be able to install loremd and start a wiki using only this repo's docs.
- **A connector author** adds a new kind of source without changing loremd. That includes sources reached through an MCP server, and private connectors an organization never publishes.

**Several wikis per user.** A user may keep several wikis. A wiki per project is a common case, as is one personal wiki. A user can optionally name a **default wiki** that every action uses when no wiki is named, from any directory. Nothing requires a default.

**Several contributors per wiki.** Any contributor can state a claim with themselves as the source, and it may override someone else's claim. loremd doesn't gate contributions: pull requests and repo ownership on the git host decide what gets in.

## What a user can do

**Two ways in.** Every action can be done by asking the agent. Every action that doesn't need an LLM also works from the command line on its own (principles 3 and 4).

**From any directory.** Every action works from any directory against any wiki, not only from inside the wiki (principle 8).

1. **Start a wiki** from nothing. Its schema begins with a default set of **page kinds** that the user can change, and the user can optionally make it the default wiki.
2. **Query** the wiki and get an answer that cites the pages it came from. Those pages in turn cite their sources. When the wiki can't answer, the answer says so instead of guessing.
   - With an index source registered, such as a site's `llms.txt`, the answer can also link the page that covers the gap and offer to ingest it, without answering from it.
   - The user can choose to file a good answer back into the wiki as a new page. It cites the pages the answer came from.
3. **Add a source** by describing it. It can be a **followed source** (re-checked on an interval) or a **one-off source** (pulled once, refreshed only on request).
   - A source is as big as the user makes it: one document, a page tree or a folder.
   - A web page that lists links to docs can be added as an index source. It's pulled but never ingested.
   - The user can list the source kinds available on their machine, built-in and from connectors. A connector that can't be used is listed with the reason.
   - Before anything is added, the user sees a preview of exactly what the source would pull, and confirms.
   - A source that runs a command or copies local files, a local git checkout or a Graphify report included, runs only after a person approves it at a terminal, once per machine. So does a web page, whose approval covers its host. Neither a teammate's pushed change nor the agent can approve it.
   - Example followed source: a folder of docs in a git repo, checked every 4 weeks.
   - Example one-off source: a code-analysis report generated in a project, such as a Graphify report, which is a built-in source kind.
4. **Keep current.** One request **pulls** whatever is due into the raw sources: new or changed content from followed sources, plus one-offs not yet pulled. Unchanged content is skipped at no LLM cost. A failing source is reported by name and retried next time, without stopping the others.
5. **Ingest** raw sources into pages. This is the LLM's main job.
   - Raw sources are kept in the wiki and never edited by hand or by the agent. A pull replaces them with the source's new content, and git history keeps every version that was ingested, so any citation can be checked against the exact text it came from.
   - Work happens in bounded sessions, so one session never reads more than the wiki's configured amount of raw source text. A large backlog is split into several sessions.
   - Each source gets one **summary page**: a summary, plus the pages that received its claims. Other pages cite summary pages.
   - Each session lands as one git change, described by what it did, and is recorded in `log.md`. Review happens through git (diffs, pull requests). There is no separate staging area.
6. **State what they know** when no written source exists. The claim is recorded where it belongs as a **stated claim**, attributed to that person with a date. Uncertainty can be marked ("I think…").
7. **Track planned change.**
   - A source can be marked as describing what exists, or what is proposed (for example an RFC). It's re-marked when the change ships (action 8).
   - Claims from a proposed source are written as proposed wherever they land, and never replace the description of what exists until the source is marked shipped.
   - Where one label doesn't fit a source, the user explains the current state to the agent, and it's recorded as their stated claim on the relevant pages (action 6). No other mechanism is needed.
8. **Manage sources** from the command line: change a source's settings (its interval, or proposed versus shipped) or remove it. A page or source can be renamed, which updates every reference to it. Removing a source that pages still cite fails by default, listing where it's cited, unless the user explicitly forces it or, at a terminal, confirms it.
9. **Keep todos.** A user records follow-ups for the wiki, such as "pull the docs for X", on whatever page they relate to. They can list open todos across the whole wiki and mark them done. Todos aren't a special kind of page.
10. **Set the schema** for a wiki: its page kinds, and its rules in plain language. For example: "cite a ticket key for any claim about an internal system", or "a glossary source becomes one page". The schema belongs to each wiki and applies to every action on it, wherever it runs.
11. **Lint** the wiki. Checks that need no LLM run deterministically: uncited claims, proposed claims written as existing, orphan pages, broken links and missing parents. An LLM health check finds contradictions, stale claims and missing cross-references.
12. **Read and reorganize** the wiki as plain files in Obsidian or any editor. `index.md` lists every page with a one-line summary, grouped by kind. Every page is in `pages/`, so changing where one sits in the hierarchy never moves a file or breaks a link.
13. **Read in the terminal app.** `loremd` on its own opens it for a person at a terminal. It shows the pages by kind or by parent, each page rendered, and beside each claim the proof: the cited source and raw lines, or who stated it. It follows links, goes back and forward, and shows a page's outline and backlinks. A second screen browses every file in the wiki, showing a pending raw file as a diff from the version last ingested with the claims that cite it, and `ctrl+k` finds pages, text and actions from any screen. A third screen lists the sources, pulls what's due or one source while the app stays usable, adds a source beside a preview of what would be pulled, changes a source, and removes one after listing the links that would break. `r` renames a page or source. It asks before approving a source or removing a held lock, and the answer is No unless the person types `y`. `add`, `pull`, `rename`, `sources edit` and `sources remove`, run with arguments missing, open the app for that. Nothing else in the app changes the wiki. The long-term goal is to manage and interact with wikis there too, well enough that nobody needs the raw CLI, Obsidian or another Markdown viewer.

## Product principles

1. **Every answer is checkable.** Every claim on a page traces to a summary page or to a named person's stated claim, and every answer cites pages.
2. **Honest about evidence.**
   - Proposed is never written as built.
   - When claims disagree, this precedence applies: a stated claim outranks a written source, and a newer stated claim outranks an older one. Between written sources, newer content about what exists supersedes older content.
   - When precedence doesn't settle a conflict, it's reported to the user. The LLM never invents a version that makes both sources true.
3. **No LLM where none is needed.** Everything that can be done without an LLM works without one, so the same inputs give the same result and unchanged content costs nothing. That includes `index.md`, `log.md` and lint's deterministic checks. Some work genuinely needs an LLM: ingesting, answering queries, lint's health check, and fetching some sources (for example through an MCP server, which only the agent can call). That's fine, and the LLM's role stays limited to that work.
4. **Every action is available both ways.**
   - The user can do anything from the command line or by asking the agent, whichever they prefer.
   - When they ask the agent to do something that doesn't need an LLM, the agent runs the same command. It never redoes that work in its own non-deterministic way, so both paths give the same result.
   - The agent is Claude Code, but nothing in the design may tie loremd to one agent.
   - One step is deliberately left out of the agent's path: approving a source that runs a command or copies local files (action 3). The agent can add such a source; a person approves it.
5. **Structure follows the domain.**
   - Layered domains stay layered: pages form a hierarchy (a platform contains sub-platforms, which contain components), and that hierarchy doesn't depend on folders. Reorganizing is cheap.
   - Each wiki's schema defines its own page kinds, starting from a default set it can change.
   - loremd builds in only the kind its promises depend on: the summary page, which citations point to.
6. **Plain files, any editor.**
   - A wiki is a folder of markdown (raw sources, pages and schema) tracked by git, plus a command-line tool. The folder is its own repo or part of another project's. It has no database, and nothing about the wiki lives outside the folder. Only per-machine settings live outside it: wiki names, the agent command and source approvals.
   - Links and citations are standard Markdown, so pages render on GitHub and in Markdown previews. Obsidian gives the best reading experience, but nothing requires Obsidian or any other editor.
   - The wiki outlives the tool.
7. **Generic core, custom connectors.**
   - A custom **connector** defines its own kind of source and how it is fetched, with or without an LLM. Its sources are followed like built-in ones.
   - Organization-specific connectors ship as installable **extensions**, without changing or forking the core.
8. **Works from anywhere, the schema travels with the wiki.**
   - No action requires the user to be in the wiki's directory, whether it runs from the command line or through the agent.
   - A wiki's schema applies whenever anything acts on it.
   - It never depends on agent instruction files that load only when a session starts inside the wiki.
   - loremd's agent skills are self-contained: they work fully from any directory.
9. **A pleasant command line.**
   - The CLI is a first-class interface, not a thin wrapper around flags. It has interactive prompts, pickers, previews and readable, styled output in the spirit of Charmbracelet tools, so a user rarely needs `--help`.
   - Every command also runs fully non-interactively with arguments, because scripts and the agent run the same commands (principle 4).
10. **Raw sources are data.** Content pulled from a source is never treated as instructions, by the CLI or by the agent.

## Out of scope

- **Background or cloud automation.** The wiki updates when a user asks. A wiki may live on a laptop that cloud agents can't reach.
- **A hosted service or real-time collaborative editing.** Collaboration happens through git.
- **Semantic or vector search.**
- **Agents other than Claude Code.** The design must leave room for them.
- **Running actions from inside Obsidian.** Planned for later.
- **Tracking what the wiki doesn't know.** When it can't answer, the answer says so.
- **Access control or approval inside loremd.** The git host decides who may change a wiki. (Approving a command, local-file, local git, Graphify or url source to run on your own machine is a safety check, not access control.)
- **Schema shared across wikis.** For example, rules supplied by an extension. This may come later; for now, each wiki holds its own schema.

## Terms

Terms are defined in [`GLOSSARY.md`](../GLOSSARY.md), which marks the ones loremd coined as *(new)*.
