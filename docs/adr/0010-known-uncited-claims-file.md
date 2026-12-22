# Known uncited claims are listed in uncited.txt

A wiki converted to loremd can hold many uncited claims, and every committing command lints the whole wiki first, so none of them could commit until all were fixed. `loremd lint --record-uncited` lists them in `uncited.txt` at the wiki root, committed with the wiki, and lint doesn't fail on them:

```text
# Uncited claims that were in this wiki before loremd checked citations.
# Lint doesn't report them. Each line is a hash of a claim's text, then its page.
# loremd commit removes a line once its claim is cited or gone. Never add lines.
3f9c2e1a0b4d Ledger
9a1b7c44e0f2 Ledger
```

Each entry is the first 12 hex characters of the SHA-256 of the claim's text, with its whitespace collapsed so rewrapping doesn't count as an edit, then a space and the page's name. Lines starting with `#` are comments. Entries are sorted by page name, then hash. Two claims with the same text on one page take two identical lines: each line excuses one claim.

The file only shrinks. `--record-uncited` refuses if it already exists, and `loremd commit` rewrites it to hold only the entries lint matched to an uncited claim, so an entry whose claim is now cited or gone is dropped. Once no entries remain, the file is removed. It covers only "claim has no footnote": every other problem still fails lint.

We key entries by page name and text, not by file and line, because names are what loremd uses for identity (architecture decision 8): moving a file or shifting lines changes nothing, but editing a claim makes it need a citation. A plain text file, not TOML or a page, gives one line per claim, so a diff shows exactly which claims were paid off.

## Considered Options

- **Ignore comments on the page,** such as `<!-- loremd: uncited -->`. They need no extra file, but they spread across every page, make it easy to excuse a new claim, and nothing makes them shrink.
- **A per-page frontmatter list.** It keeps the entries near their claims, but it edits every old page just to adopt loremd, and the CLI would own one more frontmatter field.
- **File and line entries.** They're readable, but any edit above a claim shifts every line after it.

## Consequences

- Lint prints how many known uncited claims remain, and `loremd lint --uncited` lists them by file and line.
- Recording commits like `loremd commit`, so it fails if lint finds any other problem, leaving the file in place for the next commit.
- Nothing stops someone adding lines by hand. The header says not to, and a review of the diff shows it.
