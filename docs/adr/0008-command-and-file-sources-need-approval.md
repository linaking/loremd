# Command, file, local git and report sources need a per-machine approval

A `command` source runs a shell command, and a `file` source copies local files into `raw/`. Before either runs on a machine, a person at a terminal must approve its exact target, the way `direnv allow` works. loremd shows the command, or the expanded path or glob, and asks "Approve this on this machine?" (default No). The approval is stored in the user's config, keyed by the wiki's id and a SHA-256 of the connector and the target as written on the summary page:

```toml
[[approvals]]
wiki = "01JFX3K9..."
connector = "command"
target_sha256 = "9f2c..."
target = "make docs"        # for humans, not matched
approved = 2026-12-21T14:02:11Z
```

Non-interactive runs skip unapproved sources and report them by name. There's no `--approve` flag, and `--yes` never approves. A non-interactive `add` of such a source writes its summary page unapproved and doesn't pull it. A `git` source of a remote repo needs no approval; one of a local repo does.

We chose this because a source is defined by its summary page, and summary pages arrive by `git pull` from other contributors. Without an approval, a pushed page could run arbitrary commands on every teammate's machine, or copy private files such as `~/.aws/credentials` into `raw/` for the next pull to commit and push. The agent is the second threat: the skill lets it run `loremd` freely, so a raw source that hijacks the agent could turn `loremd add command "…"` into code execution. Only a human at a TTY can grant an approval, so neither a pushed page nor the agent can. It's surprising for a CLI that otherwise runs fully non-interactively, which is why it's recorded here.

A `graphify` source copies a project's report into `raw/`, so it needs the approval too. loremd shows the expanded path of the file it would copy.

A `url` source needs one too, but it covers the host rather than the exact target ([ADR 0012](0012-url-sources-are-built-in-and-approved-per-host.md)).

## Considered Options

- **Trust the wiki** like a Makefile. Simplest, but a wiki is shared by more people than a code repo usually is, and pulls happen routinely, often through the agent.
- **An `--approve` flag** for scripts. Convenient, but the agent can pass any flag, so it reopens the hole.
- **Approve per wiki, not per target.** Fewer prompts, but an edited target would run without being seen.

## Consequences

- An approval follows the wiki's id, so it survives moves, re-clones and different mount paths. Copying another wiki's id gains nothing: the target hash must match a command already approved verbatim.
- `loremd.toml` gets an `id` written by `init`.
- A first pull of a teammate's command source, or a changed target, needs one run in a terminal. Automation must be set up interactively once per machine.
- `git` sources of a remote repo are exempt because git blocks command-running transports by default.
- `git` sources of a local repo, whether a checkout's path or a `file://` URL, copy local files into `raw/` just as `file` does, so they need the approval too. It covers the whole target, so tracking another branch of the checkout asks again. The summary page stores the checkout's path as written, like a `file` target. We considered storing the remote's URL plus a per-machine mapping to a checkout, but someone who wants the same source on every machine can add the remote's URL.
