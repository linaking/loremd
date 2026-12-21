# Connectors are executables that speak a JSON protocol

loremd fetches each kind of source through a connector. A connector outside the core is a separate executable on PATH named `loremd-connector-<kind>`, the way git and kubectl find their plugins. It talks to the CLI in JSON over stdin and stdout. The CLI accepts an executable as a connector only if its `describe` call answers with a protocol version the CLI supports. There's no registration step and no manifest.

We chose this so that anyone can add a kind of source without changing or forking loremd. That includes connectors an organization never publishes. A connector can be written in any language, and the core's own language never constrains it.

## Considered Options

- **In-process plugins** (for example, packages loaded by the core's runtime). They're simpler to write, but they tie every connector author to the core's language and its packaging.
- **Explicit registration** of each connector in the user's config. It's more deliberate, but it adds an install step every user has to repeat, and the name prefix plus the version handshake already prove an executable is a connector.

## Consequences

- Only an AI agent can call an MCP server, not a subprocess. So the protocol has a first-class mode where a connector answers with instructions for the agent. The agent fetches the content and hands it back to the CLI. When the CLI runs without an agent, these sources are reported as waiting for the agent rather than failing.
- The connector owns its pull record: the CLI stores whatever state the connector returns, unchanged, and hands it back on the next "what changed?" call. When a connector has no notion of versions, the CLI compares content hashes.
- Connectors read their own credentials from the environment. The core never sees, stores or logs them.
