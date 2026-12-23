# LLM commands have a run mode and a print mode

The LLM operations (ingest, query, state and lint's health check) need an agent. loremd never calls a model API itself. Instead each of these commands works in one of two modes:

- **Run mode:** there is an agent command (for Claude Code, `claude -p`) and the user typed the command. The CLI prepares the input, runs the agent headlessly with the skill, then lints and commits. One command, start to finish.
- **Print mode:** there is no agent command, or the agent itself called the CLI (the skill always passes `--print`). The CLI prints the schema, the input and the instructions, opens a session and takes the lock. The calling agent does the work and runs `loremd commit` to close the session.

We chose this so that every action works both from the command line and through the agent (principle 4), the agent never launches itself, and nothing ties loremd to one agent or model provider: the agent command is just a template.

**Finding the agent command.** When a person at a terminal runs a command that needs the agent, loremd uses the configured command. With none, it looks for Claude Code's `claude` on PATH, shows the exact command it would run, and asks once before saving it. If `claude` isn't there either, it asks for a command and saves that. Declining means print mode. We ask because the command grants permissions, such as accepting edits without a prompt.

**`pull` and `add` run the agent too,** for a source only the agent can reach, but only at a terminal. There the agent gets the pending calls, makes them, and hands the results back with `loremd pull --deliver`. Without a terminal they report the source as waiting, as an agent and cron both expect.

**An agent never starts another agent.** loremd sets `LOREMD_AGENT` for the agent it runs, and Claude Code sets `CLAUDECODE` in its sessions. With either set, loremd never runs an agent or asks for one, whatever flags it was given. Nor does `pull` ask it what to pull, or which source to deliver to: that's an error.

## Considered Options

- **The CLI calls a model API directly.** It's one code path, but it ties loremd to a provider, needs API keys in the CLI, and loses what the agent brings, such as MCP access for sources only the agent can fetch.
- **Agent only.** LLM operations happen only by asking the agent. It's simpler, but a user who prefers the command line can't run them from there.
- **Use a detected agent without asking.** One prompt fewer, but it grants permissions nobody agreed to.
- **Have loremd grant a source's MCP tools to the agent.** The first pull would work without setup, but a connector would then choose which tools run unasked, with any arguments. The user allows them instead, in the agent command or the agent's own settings, and loremd names the tools when a source is left waiting.
- **Let `pull` and `add` use a configured agent without a terminal.** Cron could finish MCP sources, but an agent that sets neither variable above would start a second one with a `loremd pull --due`.

## Consequences

- A print-mode session spans several processes: the command that opens it, the agent's edits, and `loremd commit`. So the session's lock has to outlive any one process, and an abandoned session needs a visible holder and an explicit `--force`, or a person's yes at a prompt, to take over.
- `loremd commit` is the single place that lints, updates `log.md`, rebuilds `index.md` and commits, whichever mode did the work. It also commits hand edits.
- In run mode the agent starts outside the wiki, so settings and hooks pushed to the wiki never run. The agent command has to grant access to `$LOREMD_WIKI` itself.
- Both modes must give the agent the same input and instructions, so the skill and the printed output share one source.
- `loremd pull` releases the wiki's lock before it runs the agent, because each delivery takes the lock and commits on its own. If the agent fails partway, the sources it delivered stay pulled and the rest stay due.
