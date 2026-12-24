# Citations are Markdown footnotes

Every paragraph, list item or table row that makes a claim is covered by at least one Markdown footnote. A footnote's definition is the word `Source:` and a standard Markdown link to the source's summary page, optionally with the raw file and line, or names the person behind a stated claim:

```markdown
The service retries failed jobs three times.[^1]

[^1]: Source: [RFC 12](<sum-RFC 12.md>), raw/sum-rfc-12/rfc-12.md:90

[^2]: Stated by Ada Lovelace <ada@example.com>, 2026-12-18 (uncertain)
```

Definitions have a blank line between them. A source citation starts with `Source:` because `[^1]: [Ledger](sum-Ledger.md)`, without a space in the path, is read as a link reference definition, and glamour mangles it.

Links are standard Markdown links, not wikilinks, because GitHub, IDE previews and glamour show a wikilink as literal text, inside footnote definitions too.

A footnote at the end of a paragraph also covers the list or table directly below it, with at most one blank line between, and one at the end of a list item covers the items nested under it. An item or row with its own footnote keeps that one. A heading's footnote, or one elsewhere in the section, covers nothing, so a citation never vouches for text added later in the section. A summary page needs no footnotes: it only summarizes its own source, which covers the whole page, and claims from other sources and stated claims go on other pages. A footnote that is there is still checked.

Citations are the on-disk format of loremd's first promise (every claim is checkable), so changing them later means rewriting every page in every wiki. We chose standard footnotes because they render as readable references on GitHub, in Obsidian and in most Markdown renderers, keep long citations out of the sentence, and give lint a fixed shape to check deterministically: a claim with no footnote, or a footnote that doesn't resolve, is an error.

## Considered Options

- **Inline footnotes** (`^[...]`). They're shorter to write, but they put long citations in the middle of the text and aren't part of GitHub Flavored Markdown, so they don't render on the git host where wikis are reviewed.
- **A per-page source list in frontmatter.** It's easy to maintain, but it can't say which claim came from which source, so a reader can't check a sentence.

- **A footnote on every item and row, and summary pages that cite themselves.** It's the simplest rule to check, but a glossary table repeats one footnote hundreds of times, and a summary page citing itself on every line tells the reader nothing new.
- **A citation covers its whole section.** It's the least to write, but a claim added later anywhere in the section would pass lint without anyone checking it against the source.

## Consequences

- A citation is also a link: a link in a footnote definition counts toward "is this source still cited?" and toward backlinks.
- Lint needs a Markdown parser that knows footnotes and links and reports exact file and line.
- Coverage depends on layout: a blank line too many between a cited paragraph and its list makes the list uncited, and lint says so.
- Lint can't tell whether an item added to a covered list comes from the covering source. The agent's instructions give such an item its own footnote.
- A wiki written before this rule can record its uncited claims and pay them off over time ([ADR 0010](0010-known-uncited-claims-file.md)).
- Qualifiers `(inferred)` and `(ambiguous)` ride on the footnote, so a claim that isn't stated outright is still marked where it's cited.
