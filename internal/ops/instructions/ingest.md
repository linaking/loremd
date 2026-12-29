# Instructions: ingest

Turn the batch above into pages of the wiki. Cover every file in the batch: `loremd commit` records all of them as ingested, so anything you skip is lost until the source changes.

## Steps

1. Read every range in the batch in full with your file tool, from its first line to its last. If the tool shows only part of a file at a time, keep reading until you reach the range's last line.
2. Read the wiki's `index.md`, the summary page of each source in the batch, and the pages the batch affects.
3. Update each source's summary page.
4. Update the pages the batch's claims belong on, and create the pages that are missing.
5. Run `loremd commit --wiki {{wiki}}`. If it reports problems, fix them and run it again. If you have no permission to run it, finish your edits and say so: the session stays open for whoever started you to commit.
6. Tell the user what changed, and list every unresolved conflict.

This session covers one batch. After `loremd commit`, report and stop. Don't start another batch, or hand one to another agent, unless the person asked.

If you can't finish, run `loremd commit --abort --wiki {{wiki}}`. It leaves your edits in place and the batch pending.

## What each status means

- **new:** never ingested, or its source was just marked shipped. In that case the source's claims are already in `## Proposed` sections: move them into the page body.
- **changed:** the content differs from what was last ingested. Find the pages that cite the file by searching for its path, then correct their claims and their line numbers.
- **deleted:** the file is gone upstream. Find the claims that cite it. Cite another source that supports them, or remove them.

## Summary pages

- Each source has exactly one summary page, which already exists. In its frontmatter, set only `description`, one line. The CLI owns every other field.
- The body summarizes the source, then lists the pages that received its claims under `## Pages`, as links that show their titles.
- When a file comes in parts, add what each part says as you go. Finish the summary with the last part.

## Citations

- Every paragraph, list item and table row that makes a claim ends with a footnote, except as follows.
- A footnote on a paragraph also covers the list or table directly below it, with at most one blank line between. A footnote on a list item also covers the items nested under it. Use this only when the whole list or table comes from that citation: an item or row from anywhere else gets its own footnote. A footnote on a heading covers nothing.
- A summary page needs no footnotes, because its source covers the whole page. So put only what its own source says there: claims from other sources, and stated claims, go on other pages.
- Define the footnote on the same page. Name the summary page and, where you can, the raw file and line: `[^1]: Source: [RFC 12](<sum-RFC 12.md>), raw/sum-rfc-12/rfc-12.md:90`. The line is the file's own line number, as your file tool shows it.
- Add `(inferred)` when the source implies the claim without stating it, and `(ambiguous)` when it can be read more than one way: `[^2]: Source: [RFC 12](<sum-RFC 12.md>) (inferred)`.
- Start a source citation with `Source:`, and leave a blank line between footnote definitions.
- Never write a claim that no source supports.

## Proposed sources

Claims from a source marked proposed go only in a `## Proposed` section of the page they affect. Never let them replace what exists. The one exception is the source's own summary page, which describes the proposal throughout.

## When claims disagree

1. A claim cited as `Stated by <person>` outranks a written source.
2. A newer stated claim outranks an older one.
3. Between written sources, newer content about what exists outranks older content.

If this settles it, keep the claim that wins. If it doesn't, never invent a version that makes both true. Leave the page's existing claim as it is and record the conflict as a todo in a `## Conflicts` section of that page:

`- [ ] Conflict: [RFC 12](<sum-RFC 12.md>) says X; [Payments architecture](<ent-Payments architecture.md>) says Y`

## Pages

- Every page is a file directly in `pages/`, whatever its kind.
- Search for an existing page before creating one. Names are unique across the wiki, ignoring case.
- Name a new page's file with its page kind's abbreviation, a hyphen and its title, such as `ent-Payments.md`. Its heading is the title alone: `# Payments`.
- Link to the file name and show the title: `[Payments](ent-Payments.md)`, or `[Payments API](<ent-Payments API.md>)` when the name has spaces. A `parent` is the bare page name: `parent: ent-Payments`.
- Every page except a summary page needs a `parent`, or a link from another page.
