# Citations are Markdown footnotes

Every paragraph or bullet that makes a claim ends with at least one Markdown footnote. A footnote's definition links the source's summary page as a wikilink, optionally with the raw file and line, or names the person behind a stated claim:

```markdown
The service retries failed jobs three times.[^1]

[^1]: [[RFC 12]], raw/rfc-12/rfc-12.md:90
[^2]: Stated by Ada Lovelace <ada@example.com>, 2026-12-18 (uncertain)
```

Citations are the on-disk format of loremd's first promise (every claim is checkable), so changing them later means rewriting every page in every wiki. We chose standard footnotes because they render as readable references in Obsidian and in most Markdown renderers, keep long citations out of the sentence, and give lint a fixed shape to check deterministically: a claim with no footnote, or a footnote that doesn't resolve, is an error.

## Considered Options

- **Inline footnotes** (`^[...]`). They're shorter to write, but they put long citations in the middle of the text and aren't part of GitHub Flavored Markdown, so they don't render on the git host where wikis are reviewed.
- **A per-page source list in frontmatter.** It's easy to maintain, but it can't say which claim came from which source, so a reader can't check a sentence.

## Consequences

- A citation is also a link: a wikilink in a footnote definition counts toward "is this source still cited?" and toward backlinks.
- Lint needs a Markdown parser that knows footnotes and wikilinks and reports exact file and line.
- Qualifiers `(inferred)` and `(ambiguous)` ride on the footnote, so a claim that isn't stated outright is still marked where it's cited.
