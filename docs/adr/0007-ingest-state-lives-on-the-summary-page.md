# Ingest state lives on the summary page

Each summary page records which of its raw files have been ingested, as an `ingested` map in its frontmatter from file path to the first 12 hex characters of the SHA-256 of the content ingested:

```yaml
raw: raw/sum-rfc-12
ingested:
  rfc-12.md: 3f9c2e1a0b4d
  appendix.md: 9a1b7c44e0f2#2/5   # a split file: parts 1-2 of 5 done
```

A raw file is pending when it has no entry, its hash differs from its current content, or it has an entry but was deleted upstream. `loremd commit` writes the hashes when it closes an ingest session, for exactly the batch the session handed the agent. Marking a source shipped clears its map, so the next ingest re-reads it and moves its proposed claims into the page body.

We chose this so that "what's left to ingest?" is answered from plain files alone, deterministically, wherever the wiki is cloned or mounted, and it survives squash merges and rebases. It keeps the source's registration, pull record and ingest progress on one page (ADR 0002), and it needs no separate queue for sources marked shipped. It's an on-disk format every wiki carries, so changing it later means migrating every summary page.

## Considered Options

- **Ask git:** a raw file is ingested if a later ingest commit exists. It adds no frontmatter, but it breaks on squash merges and shallow clones, and it can't record partial progress through a split file.
- **A separate state file** (for example `.loremd/state.json`). Easy to rewrite, but a gitignored file loses progress on a fresh clone, and a committed one is a second registry that drifts from the summary pages.
- **Save the pull record only after ingest** (Airbyte's rule). It makes "pulled" mean "ingested", but it can't express a half-done batch, and it was rejected in ADR 0006.

## Consequences

- `commit` trusts the agent finished its batch. A file the agent silently skipped is marked ingested and its claims never land. Accepted for now; the skill evals check ingest coverage.
- A pull that changes or deletes a file makes it pending without touching the map, so lint must treat a citation into a pending file (shifted line, deleted file) as expected, not as an error, until that file is re-ingested.
- Marking a source shipped costs one full re-ingest of it.
- Hashes are of raw bytes, so a connector that returns its whole content every time costs nothing when nothing changed.
