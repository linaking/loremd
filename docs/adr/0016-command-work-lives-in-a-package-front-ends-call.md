# Command work lives in a package that front ends call

The terminal app needs to do what the commands do, with answers it has already collected. The work behind the commands lives in `internal/ops` and `internal/wiki`, which never prompt, never write to the terminal and never approve a source. The cobra commands in `internal/cli` ask, call and print, and the app will do the same.

A step that needs a person is not a callback. The work is split around it, and the caller asks in between:

- **Stale lock:** taking it fails with `wiki.LockedError`, which names the holder. The caller asks, breaks that lock and tries again.
- **Taken title:** `ops.TitleProblem` says why a title won't do, and the caller asks for another.
- **Approval:** the caller checks `wiki.Approved`, and only after a person at a terminal says yes calls `wiki.Approve`. `ops.Pull` and `ops.FinishAdd` take sources already settled.

`ops.Pull` does take functions that hear its progress, since a pull runs long. They decide nothing.

The package is apart from `internal/cli` because `cli` starts the app, so the app can't import it.

## Considered Options

- **The app runs `loremd` as a subprocess.** It needs no refactor and can't drift from the commands. But the app would parse output meant for people, and a subprocess has no terminal to ask at, so it couldn't approve a source without a flag that the agent could pass too (ADR 0008).
- **Keep the functions in `internal/cli`.** No new package, but the app would have to live in `cli`, and nothing would stop the shared work from prompting.
- **Callbacks for questions.** One call per command, but a Bubble Tea app answers in a later message, so each callback would block a goroutine on the screen.
