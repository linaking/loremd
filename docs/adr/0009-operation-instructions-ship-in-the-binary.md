# Operation instructions ship in the binary, not the skill

`loremd skill install` writes a single SKILL.md of about 100 lines: the rules that must survive compaction, a table from user intent to the exact command, and the MCP pull loop. The instructions for each LLM operation (`ingest.md`, `query.md`, `state.md`, `lint.md`, `add-source.md`, `pull.md`) are embedded in the binary. Each command's `--print` output includes its instructions, with the schema and the input, in one fixed document. Run mode pipes the same document to the agent on stdin.

We chose this because an installed skill is a copy that goes stale: upgrading loremd changes its commands and checks, but the files in `~/.claude/skills/` stay as they were until someone reinstalls. With the instructions in the binary, the agent always gets the ones that match the CLI it's calling. It also makes the binary the single source for both modes, which ADR 0004 requires. It changes the first plan of one skill reference file per operation.

## Considered Options

- **Reference files in the skill**, loaded on demand, as the skill best practices suggest. It's the usual layout, but it duplicates what print mode must print anyway, and it drifts from the CLI on every upgrade.
- **Generate the skill from the binary and reinstall on upgrade.** It keeps the usual layout, but nothing makes a user reinstall, and a stale copy fails silently.

## Consequences

- The skill is only a router: it can't act without the CLI on PATH, which it needs anyway.
- `add` gains `--print`, so adding a source through the agent gets its instructions the same way.
- SKILL.md changes rarely, so reinstalling after an upgrade is seldom needed.
- The rules section appears twice, in SKILL.md and at the top of every print document, on purpose: the copy in the document is the one the agent sees after compaction mid-task.
