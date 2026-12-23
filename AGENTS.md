# AGENTS.md

## Contributing

Every change goes through a pull request, as [`CONTRIBUTING.md`](CONTRIBUTING.md) describes. Follow it.

After opening the pull request for an issue, check every acceptance criterion on the issue against the change. Tick each box the change satisfies in the issue body, then tell the user which criteria are still unmet and why.

## Code graph

When `graphify-out/graph.json` exists, ask the graph before your first grep or source read for a question about the code, and tell any subagent that explores code to do the same:

- `graphify def NAME`, `callers NAME`, `callees NAME`, `chain FROM TO`, `importers FILE`, `tests NAME` or `outline FILE` for a precise lookup.
- `graphify query "<question>"` for how a feature spans files; `graphify path "<A>" "<B>"` and `graphify explain "<concept>"` for relationships.
- `graphify-out/GRAPH_REPORT.md` only for a broad architecture review.

Then read only the lines these point to. The graph shows committed code, so read uncommitted changes directly. Without `graphify` or the graph, use normal search. Git hooks build and update the graph; leave that to them. When they have changed the committed files in `graphify-out/`, commit those after the code.

## Agent skills

### Issue tracker

Issues live in GitHub Issues on `linaking/loremd`, managed with the `gh` CLI. See `docs/agents/issue-tracker.md`.

### Triage labels

The five default roles, applied as GitHub labels. See `docs/agents/triage-labels.md`.

### Domain docs

Single-context: one `GLOSSARY.md` and `docs/adr/` at the repo root. See `docs/agents/domain.md`.
