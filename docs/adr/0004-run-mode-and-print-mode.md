# LLM commands have a run mode and a print mode

The LLM operations (ingest, query, state and lint's health check) need an agent. loremd never calls a model API itself. Instead each of these commands works in one of two modes:

- **Run mode:** the user configured an agent command (for Claude Code, `claude -p`) and typed the command. The CLI prepares the input, runs the agent headlessly with the skill, then lints and commits. One command, start to finish.
- **Print mode:** no agent command is configured, or the agent itself called the CLI (the skill always passes `--print`). The CLI prints the schema, the input and the instructions, opens a session and takes the lock. The calling agent does the work and runs `loremd commit` to close the session.

We chose this so that every action works both from the command line and through the agent (principle 4), the agent never launches itself, and nothing ties loremd to one agent or model provider: the agent command is just a template.

## Considered Options

- **The CLI calls a model API directly.** It's one code path, but it ties loremd to a provider, needs API keys in the CLI, and loses what the agent brings, such as MCP access for sources only the agent can fetch.
- **Agent only.** LLM operations happen only by asking the agent. It's simpler, but a user who prefers the command line can't run them from there.

## Consequences

- A print-mode session spans several processes: the command that opens it, the agent's edits, and `loremd commit`. So the session's lock has to outlive any one process, and an abandoned session needs a visible holder and an explicit `--force` to take over.
- `loremd commit` is the single place that lints, updates `log.md`, rebuilds `index.md` and commits, whichever mode did the work. It also commits hand edits.
- In run mode the agent starts outside the wiki, so settings and hooks pushed to the wiki never run. The agent command has to grant access to `$LOREMD_WIKI` itself.
- Both modes must give the agent the same input and instructions, so the skill and the printed output share one source.
