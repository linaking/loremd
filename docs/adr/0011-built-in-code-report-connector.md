# Code-analysis reports are read by a built-in connector

A tool such as Graphify leaves a report about a codebase in the project's folder. loremd reads it with a built-in connector driven by a table: each entry names a source kind, the report files, the title and what to do when they're missing. `graphify` is the first. The target is the project's folder.

[ADR 0001](0001-connectors-are-executables.md) makes a new kind of source a separate executable. We build this one in because it needs no install step, and because it copies local files, so it needs the approval of [ADR 0008](0008-command-and-file-sources-need-approval.md), which only a built-in connector can ask for.

It only reads. loremd never runs the tool, so a report can be stale. A symlinked output folder or report is refused, so an approved project can't redirect the copy to another file.

## Considered Options

- **A `file` source pointed at the report.** It works today, but its title is `GRAPH_REPORT`, and only the path says what it is.
- **One kind with the tool in the target** (`graphify:~/code/foo`). It keeps `loremd connectors` short, but a kind per tool reads better on summary pages.
- **Run the tool before reading.** Always fresh, but it runs code. A `command` source can do that already.
