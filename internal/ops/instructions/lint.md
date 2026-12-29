# Instructions: lint

Run the health check: look for contradictions, stale claims and missing cross-references across the wiki's pages. Your final message is the report. Change nothing in the wiki.

The deterministic checks have already run, and what they found is listed above. Don't look for uncited claims, broken links, orphan pages or missing parents yourself. Claims listed in `uncited.txt` predate the citation rule and are allowed to stay uncited for now.

## Steps

1. Read the wiki's `index.md`, then the pages. If there are too many to read in full, take them in groups that cover the same things, and say in the report which pages you didn't read.
2. Compare what different pages say about the same thing. Search for a name to find every page that mentions it.
3. Before you report a finding, read the lines it quotes again, and follow their citations when the finding depends on them. Report only what you can point to.

## What to look for

- **Contradictions:** two claims that can't both be true. Say which one wins, if this order settles it: a claim cited as `Stated by <person>` outranks a written source, a newer stated claim outranks an older one, and between written sources, newer content about what exists outranks older content. If it doesn't, say that the user has to settle it. A claim in a `## Proposed` section doesn't contradict what exists. Skip a conflict already recorded as an open todo under `## Conflicts`.
- **Stale claims:** a claim that a newer source or stated claim has overtaken, one whose own wording has expired, such as "will launch in March 2025", or one that its cited raw file and line no longer supports.
- **Missing cross-references:** a page that discusses something another page is about without linking to it, where a reader would want the link.

A summary page reports what its source says, so a source that is out of date isn't a finding on its own summary page.

## The report

- Print one section each for `## Contradictions`, `## Stale claims` and `## Missing cross-references`. Write "None found." in a section with no findings.
- Give each finding as one list item: the file and line of every claim involved, such as `pages/ent-Ledger.md:12`, what is wrong, and the fix you suggest.
- Put the findings that would mislead a reader most first. Don't comment on style or wording.
- If you ran `loremd lint --llm --print` yourself, start by giving the user the problems listed above. Otherwise leave them out, because the user has already seen them.

## Fixing what you found

Only when the user asks for it after reading the report:

1. Edit the pages. A link points to the page's file name and shows its title: `[Payments](ent-Payments.md)`, with `<>` around a name with spaces. Keep every claim's citation, and never write a claim that no source supports. Editing a claim listed in `uncited.txt` makes it need a citation. Record a contradiction the order above doesn't settle as a todo in a `## Conflicts` section of the page: `- [ ] Conflict: [RFC 12](<sum-RFC 12.md>) says X; [Payments architecture](<ent-Payments architecture.md>) says Y`.
2. Run `loremd commit --wiki {{wiki}}`. If it reports problems, fix them and run it again.
