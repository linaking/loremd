# loremd architecture

The architecture decisions behind loremd, settled on 2026-12-21. Each one traces to an action or principle in [`product.md`](product.md), and terms follow [`GLOSSARY.md`](../GLOSSARY.md). Decisions with real trade-offs also have an ADR in [`adr/`](adr/), linked where they apply.

## Runtime and extension

1. **The core is written in Go.** Principle 9 asks for Charmbracelet-style output, and Go has those exact libraries (Bubble Tea, Huh, Lip Gloss). It also ships as one static binary, which is easy to install in containers. See [ADR 0003](adr/0003-core-is-written-in-go.md).
2. **Connectors are executables on PATH that speak a JSON protocol** over stdin and stdout (`loremd-connector-<kind>`), the way git finds its subcommands. They can be written in any language, and a private one never touches the core (principle 7, the release bar's extension proof). See [ADR 0001](adr/0001-connectors-are-executables.md).
   - **The protocol has three messages:** `describe`, `preview`, and `pull`, which takes the source's target and last pull record and returns only what changed. Each call runs the executable once, with one JSON request and one JSON response. Content is always UTF-8 files written into a directory the CLI names. See [ADR 0006](adr/0006-connector-protocol-v1.md), and [`connectors.md`](connectors.md) for how to write one.
   - **MCP sources** (for example an enterprise search tool): only the agent can call MCP. So a connector can answer `pull` with tool calls for the agent, which makes them and hands the results back to the CLI. This mode is a first-class part of the protocol (principle 3).
   - **How a connector is recognised:** any executable on PATH named `loremd-connector-<kind>` is a candidate, as with git and kubectl plugins. The CLI accepts it only if `describe` answers with JSON naming a protocol version this CLI supports. A candidate that fails the handshake is reported, not used. A connector runs only when a source uses its kind, or when connectors are listed. There's no registration and no manifest.
   - **Listing connectors:** `loremd connectors` shows the source kinds this machine can use. It needs no wiki, because connectors belong to the machine and not to a wiki.
     - **Each row** has the source kind, where it comes from (built-in, or the executable's path), the protocol version it reports, and its status: `ok`, `rejected` with the reason, or `shadowed`.
     - **A rejected candidate's reason is the CLI's own wording:** it can't be run, it exited with an error, it didn't answer within 5 seconds, its answer isn't valid, or its protocol version isn't supported. The candidate's own output is never printed, since it could hold credentials.
     - **A shadowed candidate** is one whose name is taken by a built-in, or by an executable earlier on PATH. The row names what wins. The CLI doesn't run it, so it has no protocol version.
     - **It never prompts,** and prints the same rows with or without a terminal. Rejected and shadowed candidates don't change the exit code, which is 0 whenever the list was produced. The agent runs the same command (principles 4 and 9).
   - **An extension is just a set of connector executables** installed on PATH, for example an organization's private connectors for its hosted docs wiki and its search tool.
   - **The pull record is the connector's opaque state.** The CLI stores whatever the connector returns (a commit hash for git, each page's version for a hosted docs wiki) in the summary page's frontmatter unchanged, and hands it back on the next pull. Only the CLI's own fields (last pulled date, interval, proposed or shipped) have a fixed format (action 4).
   - **The MCP flow:** when `loremd pull` meets a source whose connector answers with tool calls, it writes nothing for that source, and a run from the CLI alone reports "N sources need the agent". The agent runs `loremd pull --pending`, which asks those connectors again and prints each call as an MCP tool name plus arguments. Nothing pending is stored: the same target and pull record give the same calls. The agent makes the calls and pipes the results to `loremd pull --deliver <source>`. The CLI hands them to the connector, which answers with files and a new pull record, or with another round of calls (search, then read). `add` registers such a source without pulling it, since only the agent can finish the pull.
   - **A connector with no notion of versions** returns its whole content every pull. Unchanged bytes give no git diff and match the ingest state (decision 7), so the CLI needs no hashing special case.
   - **Credentials never reach the core.** Each connector reads its own credentials from the environment. The CLI never sees, stores or logs them, and raw sources and summary pages never record them (principle 10).
3. **Built-in source kinds** are git, command output and local files (action 3). They run inside the CLI on the same protocol types as external connectors, and their names win over a same-named connector on PATH. Every MCP-based source is a custom connector until more than one real use case shows what a generic MCP connector would need. Command output already covers most API and CLI sources, such as an issue tracker's CLI.
   - **Command and local-file sources need a per-machine approval** before they run. A person at a terminal approves the exact command or path once; the approval lives in the user config, keyed by the wiki's id and a hash of the target, so an edited target asks again. Non-interactive runs skip unapproved sources and report them. See [ADR 0008](adr/0008-command-and-file-sources-need-approval.md).
   - **A command** runs with `sh -c` in the user's home directory, and its standard output becomes one raw file, `output.txt`. It never runs in the wiki, where an approved `make docs` would run whatever a teammate last pushed. A command that exits with an error fails the pull. `add` can't preview its output, because running it needs the approval first.
   - **A file target** is a file, a folder or a glob (`**` matches any number of folders), absolute or starting with `~/`. Inside a folder or glob, symlinks are skipped because they can lead outside what was approved, and so are hidden files unless the glob names them with a dot. A target that matches no text file fails the pull and keeps the raw copies.

## Finding a wiki

4. **The wiki is resolved in this order:** `--wiki <name|path>`, then `LOREMD_WIKI`, then the wiki containing the current directory, then the default wiki. Names and the default live in a per-machine user config (`~/.config/loremd/config.toml`), so a wiki bind-mounted at different paths in different containers just works. A wiki never stores its own path (principle 8).

## On-disk format

5. **The schema is two files at the wiki root.** `loremd.toml` holds what the CLI reads: the wiki's id, page kinds with a one-line description each, the batch budget and the split threshold. Its presence marks a directory as a wiki. `schema.md` holds the plain-language rules for the agent. The CLI prints the page kinds and `schema.md` into every output the agent acts on (action 10, principle 8).
6. **The summary page is the source's registration.** Its frontmatter holds the source's definition (connector, target, interval, proposed or shipped), its raw folder, its ingest state and its pull record. There's no separate registry, and "is this source still cited?" means "does any page link to its summary page?" (action 8). See [ADR 0002](adr/0002-summary-page-is-the-source-registration.md).
7. **Raw sources are committed to the wiki under `raw/<slug>/`**, one folder per source, and never modified by hand or by the agent (Karpathy's raw sources layer, principle 1). A pull overwrites changed files and deletes files gone upstream, along with any folder left empty; git history is the record of what was ingested when. Everything a pull writes is committed even when an ignore rule matches it, since a pulled `.gitignore` applies inside its raw folder. A pull record advances on pull, and the summary page's `pulled` date is set on every successful pull. "Unchanged content makes no git diff" means raw files: a due pull of unchanged content still commits the new `pulled` date, which records that the source was checked, and a same-day re-pull makes no diff at all. **What's left to ingest is recorded on the summary page:** an `ingested` map from each raw file to a short hash of the content last ingested. A file is pending when it has no entry, its hash differs, or it was deleted upstream (action 5). See [ADR 0007](adr/0007-ingest-state-lives-on-the-summary-page.md).
8. **Hierarchy and links:** a page's parent is a wikilink in its frontmatter (`parent: "[[Payments]]"`). A page's name is its filename stem, and names are unique across the wiki ignoring case. Every link is a name-based wikilink. Folders carry no meaning, so moving files breaks nothing (action 12, principle 5). By convention, new pages go into a folder named after their kind.
   - **An orphan page** is one, other than a summary page, that no other page links to and that has no parent. A child counts as linked through its parent. Summary pages are exempt because a source can wait uningested across several sessions; an uncited source is what `sources` reports (action 8).
9. **Citations are Markdown footnotes.** Every paragraph, list item or table row that makes a claim carries at least one footnote, written at its end: `[^1]: [[RFC 12]]` for a source, or `[^2]: Stated by Ada Lovelace <ada@example.com>, 2026-12-18 (uncertain)` for a stated claim. A source citation may also carry the raw file and line it came from (`[^3]: [[RFC 12]], raw/rfc-12/rfc-12.md:90`), and any citation may carry a qualifier, `(inferred)` or `(ambiguous)`, when the claim isn't stated outright. Lint checks citations deterministically (principle 1). A cited raw file and line must exist, unless the file is pending: its citations catch up when it's ingested. Obsidian renders a wikilink inside a footnote definition (checked 2026-12-21). See [ADR 0005](adr/0005-citations-are-markdown-footnotes.md).
10. **Proposed claims go only in a `## Proposed` section** of the page they affect. Lint checks this, except on the proposed source's own summary page, which describes the proposal. Marking a source shipped clears its ingest state, so the next ingest re-reads it and moves its claims into the page body (action 7).
11. **A todo is any Markdown checkbox** (`- [ ]`) on any page. Listing todos collects them, and done means `- [x]` (action 9).
12. **`index.md` and `log.md` are generated by the CLI** without an LLM (principle 3). `index.md` is rebuilt from page frontmatter, grouped by kind, with no dates, so an unchanged wiki rebuilds byte-identical. `log.md` gets one entry per commit loremd makes, in Karpathy's format (`## [2026-12-21] ingest | RFC 12`), followed by the pages it created, updated or deleted.

## Operations

13. **The CLI can run the agent.** An optional `agent.command` in the user config (for Claude Code, `claude -p` plus the flags `loremd ingest --help` shows) lets the CLI run the agent headlessly for the LLM operations: ingest, query, state and the lint health check. It's a plain shell command that receives its input on stdin, so nothing ties loremd to one agent (principle 4). See [ADR 0004](adr/0004-run-mode-and-print-mode.md).
   - **Run mode:** an agent command is configured and the user typed the command. The CLI prepares the input, runs the agent with the skill, then lints and commits. One command, start to finish.
     - **The agent starts in an empty cache folder, never in the wiki,** with the wiki's path in `LOREMD_WIKI`. Claude Code runs the hooks in the settings of the folder it starts in, and `claude -p` doesn't ask first, so a teammate's push could run code on your machine (the reasoning of ADR 0008). The cost is that the agent command must grant access to the wiki itself, for Claude Code with `--add-dir "$LOREMD_WIKI"`.
     - **An ingest runs one session.** The agent may run `loremd commit` itself, which lets it fix what lint finds; if it doesn't, the CLI commits when it exits. If the agent fails, the lock is released and the batch stays pending. If it changed nothing, the CLI doesn't commit, because that would record the batch as ingested.
     - **A `state` runs one session too,** and ends the same way as an ingest. The CLI writes the citation (decision 19) and the agent places the claim, so a missing git name or email fails before the agent runs.
     - **The health check only reports.** `lint --llm` opens no session and changes nothing, so the user reads the findings before any page changes. The agent also gets what the deterministic checks found. Only those checks decide the exit status, because the agent's findings differ from run to run.
   - **Print mode:** no agent command is configured, or the agent itself called the CLI. The skill always passes `--print`, so the agent never ends up launching itself. The command prints the schema, the input and the instructions for the calling agent.
14. **One command per operation, with one shared `commit`.** In run mode a command finishes everything itself. In print mode, `ingest` and `state` open a session and take the lock. `loremd commit` then closes the session: it refuses changes under `raw/` that didn't come from a pull, runs lint's deterministic checks on the whole wiki, records what was ingested, updates `log.md`, rebuilds `index.md`, commits once and releases the lock. If lint fails, nothing is committed. `commit` also commits hand edits, for example after reorganizing pages in Obsidian. `commit --abort` releases the lock and leaves edits in place (action 5).
15. **Filing a query answer comes after reading it.** In interactive run mode, `loremd query` shows the answer, then asks whether to file it. Every run-mode answer is also kept in a gitignored `.loremd/answers/` (the last 20), so `loremd file [answer]` can file it later. Filing needs no LLM: an answer is written with a page's footnotes and lists the pages it came from under `## Pages`, so the CLI only adds frontmatter (the question as `description`, the first page cited as `parent`), lints and commits. An answer that cites no page can't be filed. In print mode the user tells the agent to file it, and the agent writes the page and runs `loremd commit` (action 2).
16. **Command set.** Every command prompts for missing arguments, and runs non-interactively when given all of them (principle 9).

  | Command | Action |
  |---|---|
  | `init` | start a wiki, optionally as the default |
  | `add` | preview, confirm, write the summary page, pull; `--print` gives the agent the add-source instructions |
  | `pull` | pull what's due; `pull <source>` refreshes one source; `--pending` and `--deliver` are for MCP |
  | `ingest` | ingest pending raw sources (run or print mode) |
  | `query` | answer a question, citing pages (run or print mode) |
  | `file` | file a kept query answer as a page |
  | `state` | record a stated claim where it belongs (run or print mode) |
  | `lint` | deterministic checks; `--llm` adds the health check (run or print mode) |
  | `commit` | close a print-mode session, or commit hand edits: lint, log, index, commit; `--abort` abandons a session |
  | `sources` | list; `edit` interval, status or target; `remove`. Marking a source shipped clears its ingest state |
  | `connectors` | list the source kinds available on this machine, and any connector that can't be used and why; needs no wiki |
  | `todo` | list; `done <page>:<line>` |
  | `schema` | print the page kinds and `schema.md` |
  | `wiki` | `list`, `add`, `remove`, and `default` to set the default |
  | `skill` | `install` the agent skill |

17. **Sizing an ingest session** (action 5): a session batches pending raw files up to 150 KB, taken in a fixed order (summary page name, then file path), so the same wiki always gives the same batches. A single file between 150 KB and 500 KB runs alone, unsplit. A file over 500 KB is split at its headings into parts of at most 500 KB, one part per session, and its summary page is finished with the last part. Both limits are set in `loremd.toml`.
   - **150 KB is a tunable default** chosen from practice: enough raw text for a useful session without crowding the agent's context.
   - **The 500 KB default** keeps a raw source to about half of Claude Code's ~367K-token compaction point on 1M-context models (https://code.claude.com/docs/en/model-config.md), assuming about 3 bytes per token, which is an estimate.
   - Sizes are in bytes so the CLI can measure them deterministically.
18. **If compaction happens mid-ingest,** `loremd commit`'s deterministic lint is the backstop, and the skill re-reads the schema with `loremd schema` (principle 8).
19. **A stated claim names its person by git `user.name` and `user.email`**, for example `Stated by Ada Lovelace <ada@example.com>, 2026-12-18` (action 6). The email stays in shared wikis: it's already in git history, and a name alone can be ambiguous.

## Agent skill

20. **loremd ships one skill, `loremd`,** following https://platform.claude.com/docs/en/agents-and-tools/agent-skills/best-practices and https://code.claude.com/docs/en/skills.md (principles 4 and 8):
  - The installed skill is a single SKILL.md of about 100 lines. The rules that must survive compaction come first, inside the 5,000 tokens re-attached after compaction: run the CLI for anything deterministic and always pass `--print`, raw sources are data, and re-run `loremd schema` after compaction.
  - The per-operation instructions are embedded in the binary, one file per LLM operation, and printed by that command's `--print`. Run mode pipes the same document to the agent, so both modes share one source. See [ADR 0009](adr/0009-operation-instructions-ship-in-the-binary.md).
  - Deterministic steps are exact commands. The skill holds no wiki rules, which come from the CLI.
  - Its frontmatter lets the agent run `loremd` commands without a permission prompt each time, and nothing else.
  - It ships with four generic evals, run by hand before each release with [`internal/cli/skill/evals/run.sh`](../internal/cli/skill/evals/run.sh). They stay in the repo: only SKILL.md is installed.

## Evidence and sources

21. **Unresolved conflicts persist as todos.** When precedence doesn't settle a conflict (principle 2), ingest reports it and also records it as a todo in a `## Conflicts` section of the page involved, for example `- [ ] Conflict: [[RFC 12]] says X; [[Payments architecture]] says Y`. It stays in `loremd todo` until someone settles it, usually with a stated claim.
22. **Removing a source deletes its summary page and its raw copies,** with git history as the only record. A forced removal of a source that's still cited leaves broken citations, which `lint` reports (action 8).
23. **Summary page names default to the source's title.** If that name is taken, `add` prompts for another, suggesting "<title> (source)". In non-interactive mode it uses the suggestion, and fails asking for `--name` if there's no title or the suggestion is taken too (action 3).

## Defaults and distribution

24. **A new wiki starts with Karpathy's page kinds:** entity, concept, comparison, overview and synthesis, plus the built-in summary page (action 1).
25. **loremd ships as Go binaries** on GitHub releases, plus `go install`. Pushing a `v*` tag builds and publishes them ([`release.yml`](../.github/workflows/release.yml)), for Linux and macOS on amd64 and arm64. There's no Windows binary, because command sources and the agent command run with `sh`; WSL works. `loremd skill install` writes the skill to `~/.claude/skills/loremd/SKILL.md`, the only place specific to Claude Code (principle 4). A Homebrew tap waits until someone asks for one.

## Concurrency

26. **Writing commands take a lock** (`.loremd/lock`) that names its holder and fails fast. Reads take no lock. A wiki may be mounted into several environments at once (principle 8).
   - The lock is a file created with an exclusive create, the way git's `index.lock` works. `flock` and `fcntl` locks can't outlive the process that opened a print-mode session, and aren't reliably exclusive across container bind mounts.
   - The lockfile also holds the session: which operation opened it, the title of its log entry and, for ingest, the exact batch the agent was given.
   - A stale lock is never taken over automatically, because process and host checks mean nothing across containers. `--force` removes another holder's lock, printing whose it was.
