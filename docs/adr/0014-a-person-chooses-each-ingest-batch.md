# A person chooses each ingest batch

`loremd ingest --plan` lists the pending batches without opening a session. In print mode the calling agent shows that plan, asks the person where to start, and ingests one batch per request in its own session, never through a subagent. Run mode already takes one batch per command.

We chose this because an agent told to ingest until nothing was pending took a large backlog as one job, then handed it to a background subagent when its context filled up. The person never saw the scale of the work or chose where to start, and stopping it left a stale lock and no report.

`--from` names a start point, a source or one of its raw files, not a batch number. Batches are cut greedily from the first pending file, so ingesting a later batch first changes where the earlier ones end, and a batch number then means something else. A source and file name stays valid while the file is pending.

The other batches aren't recorded as todos. A todo naming a batch's first file stops matching the plan once the batches regroup, and `--plan` already lists the current ones.

## Considered Options

- **`--batch N`:** shorter to type, but the number means something else after any ingest or pull.
- **Keep looping, but forbid subagents:** the person still couldn't see or choose the work.

## Consequences

- A large backlog takes one request per batch.
- Nothing in the CLI enforces the one batch or bans delegating. The skill and the ingest instructions say so.
