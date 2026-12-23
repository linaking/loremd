# Contributing to loremd

Thanks for helping. This guide covers what fits, how to check your change, and how a pull request gets merged. It links to the docs that already explain the details.

## What fits

- Read [`docs/product.md`](docs/product.md) first, including [Out of scope for v1](docs/product.md#out-of-scope-for-v1).
- Open an issue before a large change, so we can agree on it before you build it.
- A new kind of source is usually a separate connector, not a change to the core. See [Writing a connector](docs/connectors.md) and [ADR 0001](docs/adr/0001-connectors-are-executables.md).
- Nothing specific to one organization goes in this repo. Keep it in a private connector or your own wiki.

## Setup and checks

Install the Go version named in [`go.mod`](go.mod). Then run the same checks CI runs:

```sh
go vet ./...
go build ./...
go test ./...
```

## Code graph (optional)

`graphify-out/` holds a committed graph of the code, built by [Graphify](https://pypi.org/project/graphifyy/), that you and your coding agent can query. To keep it current, set up once per clone:

```sh
uv tool install graphifyy   # or: pipx install graphifyy
graphify hook install
```

The git hooks then update the graph in the background after a commit, checkout, merge or rebase, without model calls. Commit the updated `graphify-out/` files after your code commit; a commit of only those files doesn't rebuild them. If they block a checkout, discard them with `git restore graphify-out`.

## Design changes

- Use the terms in [`GLOSSARY.md`](GLOSSARY.md).
- When a decision changes, add or update an ADR in [`docs/adr/`](docs/adr/).

## Skill evals

[`internal/cli/skill/evals/run.sh`](internal/cli/skill/evals/run.sh) checks the agent skill against a real agent. It costs tokens and needs a Claude Code login, so you aren't expected to run it. The maintainer runs it when a change touches the skill.

## Pull requests

1. Fork the repo and create a branch.
2. Link the issue your pull request addresses.
3. CI must pass.
4. The maintainer reviews, approves and merges.

The maintainer's own changes go through a pull request too, without needing an approval.

## Security

Report vulnerabilities privately, not in an issue. See [`SECURITY.md`](SECURITY.md).
