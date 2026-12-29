# loremd

loremd keeps an LLM-written wiki of a domain, built from sources spread across many systems, where every claim can be traced back to where it came from. It implements Andrej Karpathy's [LLM Wiki](https://gist.github.com/karpathy/442a6bf555914893e9891c11519de94f) pattern.

Terms from Karpathy's pattern keep his meaning. Terms marked *(new)* are loremd's own, coined only for behaviors his pattern doesn't cover.

## Language

### The wiki

**Wiki**:
One folder tracked by git, holding a domain's **raw sources**, **pages** and **schema**; nothing about it lives outside that folder. It is either its own repo or a folder of another project's repo.
_Avoid_: Vault, knowledge base, repo (when the wiki is meant)

**Page**:
An LLM-written markdown file in the **wiki**, part of Karpathy's wiki layer. Each page has a **page kind** and, optionally, a **parent page**.
_Avoid_: Note, article, doc

**Page kind** *(new)*:
What a **page** is, for example entity, concept or decision. Each **wiki**'s **schema** defines its own page kinds, except the built-in **summary page**, and gives each an **abbreviation**.
_Avoid_: Page type, type, kind (on its own)

**Abbreviation** *(new)*:
The short form of a **page kind**, such as `ent` for entity, that starts the **name** of each of its **pages**.
_Avoid_: Prefix, code, tag

**Title** *(new)*:
What a **page** is called where people read it: in its heading and in links to it. Pages of different **page kinds** can share a title.
_Avoid_: Name (when the title is meant), label

**Name** *(new)*:
A **page**'s file name without `.md`: its **page kind**'s **abbreviation**, a hyphen and its **title**, such as `ent-Payments`. It's unique across the **wiki**, ignoring case, and links point to it. A **source**'s name is its **summary page**'s.
_Avoid_: Slug, ID, title (when the name is meant)

**Parent page** *(new)*:
The **page** another page sits under in the wiki's hierarchy. The hierarchy never depends on folders: every **page** is in one folder, `pages/`.
_Avoid_: Folder, category

**Schema**:
A **wiki**'s **page kinds** plus its plain-language rules for how **pages** are written and how its operations behave. It belongs to that one wiki and applies to every action on it.
_Avoid_: House rules, config, instructions

**Summary page**:
The one **page** per **source**. It registers that source, records its **pull record** and **ingest state**, summarizes it, and is the page other pages cite.
_Avoid_: Source page, registry entry

**`index.md`**:
The catalog of every **page**, with a one-line summary each, grouped by **page kind**.
_Avoid_: Table of contents, TOC

**`log.md`**:
The append-only record of every operation that changed the **wiki**.
_Avoid_: Changelog, history

**Todo** *(new)*:
A follow-up recorded as a checkbox on the **page** it relates to, listable across the whole **wiki**. It is not a special kind of page.
_Avoid_: Task, issue, action item

**Default wiki** *(new)*:
The **wiki** that actions use when none is named, set per machine. It's optional.
_Avoid_: Current wiki, active wiki

### Sources

**Source**:
Something a user adds for the **wiki** to learn from, such as one document, a page tree, a folder in a git repo, a command's output, a local file or an MCP call. It lives outside the wiki. Its copy inside the wiki is its **raw sources**.
_Avoid_: Input, feed, document (when a source is meant)

**Raw sources**:
The copies of **pulled** content that **pages** are **ingested** from. They're kept in the **wiki** and never edited, and only a **pull** replaces them. A file a person drops into the **wiki**'s raw folder becomes the raw sources of a new **source**, which is never **pulled**.
_Avoid_: Cache, snapshot, mirror

**Followed source** *(new)*:
A **source** that's **pulled** again whenever its interval comes due.
_Avoid_: Subscribed source, watched source, recurring source

**One-off source** *(new)*:
A **source** that's **pulled** once and refreshed only when a user asks.
_Avoid_: Static source, manual source

**Index source** *(new)*:
A `url` **source** that lists links to docs, such as an `llms.txt`. It's **pulled** but never **ingested**, so its links never become **pages** or **claims**. A **query** the wiki can't answer follows them to find the page to add.
_Avoid_: Index (on its own, which reads as `index.md`), catalog, sitemap

**Target** *(new)*:
What a **source** points at, in its **connector**'s terms, for example a repo path, a command or a page ID.
_Avoid_: URL, location, address

**Checkout** *(new)*:
A git repo's working copy on the user's machine, used as a git **source**. loremd reads it as it is on disk, or **tracks** a branch.
_Avoid_: Clone, local repo, working directory

**Track** *(new)*:
**Pull** a **checkout**'s source from a branch of its origin instead of from the files on disk, leaving the user's branches and files alone.
_Avoid_: Follow (that's a **followed source**), sync, watch

**Source kind** *(new)*:
The kind of thing a **source** is (git, command, file, url, graphify, or one a **connector** defines), which decides the connector that **pulls** it.
_Avoid_: Source type, kind (on its own)

**Connector** *(new)*:
The code that knows how to **pull** one **source kind**.
_Avoid_: Plugin, adapter, fetcher, integration

**Extension** *(new)*:
An installable set of **connectors**, for example an organization's private ones.
_Avoid_: Plugin, add-on, package

**Approval** *(new)*:
A person's per-machine permission for one command, local-file, **checkout** or graphify **source** to run, given at a terminal for its exact **target**, or for a url **source** to request any page of its host.
_Avoid_: Trust, allow-listing, permission (on its own)

### Operations

**Pull** *(new)*:
Copy whatever is due from **sources** into the **raw sources**, done by each source's **connector**.
_Avoid_: Fetch (which saves nothing), sync, refresh, import

**Pull record** *(new)*:
What a **source**'s last **pull** returned, kept on its **summary page**, so the next pull gets only what changed.
_Avoid_: Cursor, checkpoint, sync state

**Fetch** *(new)*:
Print one web page on an approved host, changing nothing in the **wiki**. It's how a **query** follows an **index source**'s links.
_Avoid_: Pull (which saves to the **raw sources**), download

**Ingest**:
Turn **raw sources** into new or updated **pages**. It needs an LLM.
_Avoid_: Distill, process, import, compile

**Ingest state** *(new)*:
The record, kept on each **summary page**, of which of its **raw sources** have been **ingested** in their current form. Any other raw file is **pending**.
_Avoid_: Queue, progress

**Pending** *(new)*:
Describes a raw file whose current content hasn't been **ingested** yet: it's new, it changed, or it was deleted upstream.
_Avoid_: Unprocessed, dirty, stale

**Session** *(new)*:
One bounded run of an LLM operation that lands as a single commit. An **ingest** session reads no more raw text than the **wiki** allows, so a large backlog takes several sessions.
_Avoid_: Job, run, batch

**Query**:
Ask the **wiki** a question and get an answer that cites **pages**. A good answer can be filed back as a new page.
_Avoid_: Search, ask, lookup

**Lint**:
Check the **wiki**'s health. Some checks need no LLM, and the **health check** is the part that does.
_Avoid_: Validate, audit, check (on its own)

**Health check**:
The LLM part of **lint**, which looks for contradictions, stale claims and missing cross-references.
_Avoid_: LLM lint, review

### Claims and evidence

**Claim**:
One statement a **page** makes about the domain: a paragraph, list item or table row. Every claim is covered by a **citation**, except a **known uncited claim**.
_Avoid_: Fact, assertion

**Citation**:
The reference that ties a **claim** to its **summary page** or to the person behind a **stated claim**. It can be marked inferred or ambiguous when the claim isn't stated outright. A citation on a paragraph also covers the list or table directly below it, and one on a list item covers the items nested under it. A **summary page**'s own source covers the whole page.
_Avoid_: Source (when the reference is meant), reference, footnote (when the concept is meant)

**Known uncited claim** *(new)*:
A **claim** without a **citation** that was in the wiki when its `uncited.txt` was recorded. Lint doesn't fail on it until its text changes.
_Avoid_: Baseline, legacy claim

**Stated claim** *(new)*:
A **claim** whose source is a named person's word, with a date, optionally marked uncertain.
_Avoid_: Assertion, manual claim, note

**Proposed / shipped** *(new)*:
A **source**'s mark for whether it describes an intended change or what already exists. Claims from a proposed source stay separate from the description of what exists until the source is marked shipped.
_Avoid_: Draft / final, planned / done, status

**Conflict** *(new)*:
Two **claims** that disagree when precedence doesn't settle it: a **stated claim** outranks a written **source**, a newer stated claim outranks an older one, and newer content about what exists outranks older content. An unsettled conflict is reported to the user and recorded as a **todo**.
_Avoid_: Contradiction (for an unsettled conflict), discrepancy

### Running loremd

**Agent**:
The LLM agent a user talks to (Claude Code). loremd gives it a skill that calls the CLI.
_Avoid_: Assistant, bot, model

**Run mode** *(new)*:
The CLI runs the **agent** itself for an LLM operation, then **lints** and commits, all in one command.
_Avoid_: Headless mode, auto mode

**Print mode** *(new)*:
The CLI prints the **schema**, input and instructions for an **agent** that's already running, which does the work and then closes the **session** with a commit.
_Avoid_: Dry run, manual mode
