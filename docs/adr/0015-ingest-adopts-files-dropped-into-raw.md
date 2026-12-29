# Ingest adopts files dropped into raw/

`loremd ingest` turns each new file or folder directly under `raw/` into a source. It moves it to `raw/<slug>/`, writes its summary page and commits both, with no `add` and no approval. A loose file is one source, and a folder is one source holding its files with their layout. The page takes its title from the file or folder name. Such a source has no connector, target or interval, so `pull` skips it.

We chose this because dropping a file into the raw collection is how the LLM Wiki pattern works. Before, the file had to be saved elsewhere, added with `add file --once`, approved and then deleted to keep one copy.

Here loremd creates the summary page that registers the source ([ADR 0002](0002-summary-page-is-the-source-registration.md)) itself, so a taken name stops ingest and asks the person to rename the file. No suffix is added.

An agent that can write files could put a private file in `raw/` and have it committed, which [ADR 0008](0008-command-and-file-sources-need-approval.md) stops it from doing through `loremd`. We accept that: such an agent can already paste the content into a page and commit it.

## Consequences

- Only new files are accepted. A changed or deleted committed raw file is still refused, and so is a new file inside a source's raw folder, which a later pull could delete.
- A binary file or symlink anywhere in a dropped entry stops ingest, and every entry is checked before any is moved.
- Ignored files and dotfiles are left where they are. loremd never commits an untracked dotfile under `raw/`; only a pull commits one.
- Only `ingest` adopts. `commit` and `state` still refuse a dropped file, including one dropped while a session is open.
