# Writing a connector

A connector teaches loremd a new **source kind**. It's any executable on PATH named `loremd-connector-<kind>`, in any language. There's nothing to register. The reasons behind the design are in [ADR 0001](adr/0001-connectors-are-executables.md) and [ADR 0006](adr/0006-connector-protocol-v1.md), and [`examples/loremd-connector-webdoc`](../examples/loremd-connector-webdoc/main.go) is a complete one.

loremd runs the executable once per message, with one JSON request on stdin, and reads one JSON answer from stdout.

## Messages

**`describe`** is the handshake. Answer within 5 seconds, without needing credentials or the network.

```json
{"protocol": 1, "message": "describe"}
{"protocol": 1, "kind": "webdoc", "summary": "A page's path on the docs server"}
```

`summary` is what a user sees when asked for a target. A built-in kind (such as `git`) always wins over an executable of the same name.

Run `loremd connectors` to check that loremd accepts yours. It lists every connector on this machine, and why one can't be used: `rejected` when the handshake failed, `shadowed` when a built-in or an executable earlier on PATH has its name. It never shows your output, not even an `error` you answer with; `loremd add <kind>` does show that.

**`preview`** says what a pull would write, before the user confirms adding the source. `title` becomes the summary page's default title.

```json
{"protocol": 1, "message": "preview", "target": "guide/setup.md"}
{"title": "setup", "files": ["setup.md"]}
```

**`pull`** writes what changed since `pull_record` into `dir`, as UTF-8 text files, then answers with a new pull record.

```json
{"protocol": 1, "message": "pull", "target": "guide/setup.md", "pull_record": {"etag": "\"1\""}, "dir": "/tmp/loremd-pull-123"}
{"pull_record": {"etag": "\"2\""}, "deleted": ["old.md"]}
```

- `pull_record` is yours: any JSON. loremd stores it and hands it back without reading it.
- `deleted` lists files gone upstream.
- With no `pull_record` (the first pull, or after the target was edited), write everything and answer `"complete": true`.
- If you can't tell what changed, write everything and answer `"complete": true`. loremd deletes whatever you didn't write, and unchanged files make no diff.
- When nothing changed, write nothing and return the same `pull_record`.

## Errors and credentials

Answer any message with `{"error": "..."}` to say what went wrong. loremd shows that text to the user.

Read credentials from the environment, which you inherit. loremd never shows your stderr or an answer it can't parse, since either could hold a credential. It does show or store what you answer on purpose (`error`, `title`, `files`, `calls`, `pull_record`), so keep credentials out of those.

A target can arrive from a teammate's `git push`. Treat it as untrusted: don't run it, and don't let it choose where a credential is sent.

## Sources only the agent can reach

Only the agent can call an MCP server. When you need one, answer `pull` with the calls to make instead of files:

```json
{"calls": [{"tool": "mcp__docs__search", "arguments": {"query": "payments"}}], "state": {"round": 1}}
```

loremd writes nothing. At a terminal it runs the user's agent to make the calls; otherwise it reports that the source needs the agent. `loremd pull --pending` asks you again and prints the calls, so the same target and pull record must give the same calls. The agent makes them and pipes the results to `loremd pull --deliver <source>`, which sends you another `pull` with the results added:

```json
{"protocol": 1, "message": "pull", "target": "payments", "dir": "/tmp/loremd-pull-456",
 "results": [{"tool": "mcp__docs__search", "arguments": {"query": "payments"}, "result": [{"id": "p1", "version": 3}]}],
 "state": {"round": 1}}
```

Answer with files and a pull record, or with another round of calls. Each delivery holds only the latest round's results. `state` is optional: put in it whatever a later round needs from an earlier one, since loremd stores nothing between rounds.

Answer `preview` with your first `calls` instead of `files`.
