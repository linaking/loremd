# `loremd` on its own opens a terminal app, for a person only

Reading a wiki took Obsidian or another Markdown viewer, and checking a claim meant opening its raw file by hand. `loremd` with no arguments now opens an app (`internal/tui`) that shows each page with the proof beside it. More screens join it as tabs.

A command a person runs with arguments missing opens the app on its screen, once that screen exists. The app asks with the command's own Huh questions (`tui.Commands`), so the two can't drift apart.

Its rules:

- **Only a person at a terminal gets it.** Agents, pipes, `ACCESSIBLE` and `TERM=dumb` get the help. An agent with a terminal would hang in it, and a full-screen app can't be read by a screen reader.
- **Every command still works without it.** It's a second front end over `internal/wiki` and `internal/ops` ([ADR 0016](0016-command-work-lives-in-a-package-front-ends-call.md)), so nothing can be done only there (principle 4).
- **Wiki text is data.** A teammate's push can put anything in a page or a raw file. Control characters never reach the terminal, only web links are clickable, only web links and images inside the wiki are opened outside, and no file outside the wiki is read.
- **The 16 ANSI colors**, like the commands ([ADR 0003](0003-core-is-written-in-go.md)).

## Consequences

- Glamour says nothing about where a claim lands, so the app marks claims, links and headings in the Markdown with zero-width Unicode tag characters and finds them in what Glamour renders. A Glamour or Lip Gloss upgrade that measures or drops them breaks the proof pane; the tests in `internal/tui` catch that.
- A failed pull leaves a mark in the wiki's ignored `.loremd/` folder, so the app can show it. The mark is per machine.
