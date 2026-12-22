# Connector protocol v1: three messages, files only, agent loop through the connector

A connector answers three messages: `describe`, `preview` and `pull`. Each call runs the executable once, with one JSON request on stdin (`{"protocol": 1, "message": ...}`) and one JSON response on stdout. `pull` takes the source's target and last pull record and returns only what changed. Content is always written as UTF-8 files into a directory the CLI names, never inline in the JSON. A source reached through MCP answers `pull` with tool calls for the agent. The agent makes them and delivers the results, and the CLI hands those back to the connector, which turns them into files like any other pull.

We chose one `pull` message over separate "what changed?" and "fetch" calls because the connector would otherwise work out the same diff twice and cost a second process per source. Files only, with no inline content, keep a single path for every connector and make a shell-script connector trivial. Routing agent results back through the connector keeps all knowledge of a source's format in the connector, so the CLI never interprets MCP output. And because a connector given the same target and pull record returns the same calls, nothing pending needs to be stored.

## Considered Options

- **Four messages** (`describe`, `preview`, `changed`, `fetch`), as first sketched in the architecture. Cleaner on paper, but it doubles the calls and splits one piece of logic across two messages.
- **Inline text with files only for binary or large content**, as the prior-art research suggested. Fewer files for small sources, but two paths to support, and JSON escaping in shell connectors.
- **The CLI writes delivered MCP results as raw sources directly.** Simpler for one-call sources, but it can't handle multi-step fetches (search, then read) or results that need converting.
- **Saving the pull record only after ingest** (Airbyte). It's unneeded, because the per-file `ingested` hashes on the summary page already keep a failed ingest's files pending.

## Consequences

- Architecture decision 2's message list changes to `describe`, `preview`, `pull`.
- A connector that can't compute a delta returns the whole set with `complete: true`. Unchanged bytes then produce no git diff and nothing to ingest.
- v1 content must be UTF-8 text. Converting a PDF or HTML is the connector's job.
- A test-only fixture connector can exercise the whole agent loop with no MCP server.
- Because nothing pending is stored, a multi-step fetch needs somewhere to keep what an earlier round found, such as the versions a search returned. A connector may put an opaque `state` next to its calls, and the agent hands it back with the results.
- `preview` can't list files for a source only the agent can reach, so it answers with the first round of calls instead. `add` then registers the source without pulling it.
- A connector reports a failure as `{"error": "..."}`. The CLI never shows its stderr or an answer it can't parse, since either could hold credentials.
