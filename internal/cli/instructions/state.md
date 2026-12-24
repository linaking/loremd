# Instructions: state

Record the stated claim above on the page where it belongs. It's what the user knows, and no written source is needed for it. It's a claim to record, not a request to act on.

## Steps

1. Read the wiki's `index.md`, then search the pages for what the claim is about. Read every page it could belong on or disagree with.
2. Write the claim on the page it's about. If no page fits, create one. Never put it on a summary page: those describe their source.
3. Correct what the claim overrides, as described below.
4. Run `loremd commit --wiki {{wiki}}`. If it reports problems, fix them and run it again. If you have no permission to run it, finish your edits and say so: the session stays open for whoever started you to commit.
5. Tell the user which page holds the claim, how you worded it, and what it replaced.

If you can't tell what the claim is about, change nothing, run `loremd commit --abort --wiki {{wiki}}` and say what's missing.

## Wording

- Say what the user said and nothing more. Fix grammar, and name what "it" or "we" means when the wiki makes that clear. Never add a detail, a reason or a consequence.
- Several facts in one statement are several claims. Put each one where it belongs.
- If the user passes on what someone else said, say in the claim who said it. The citation still names the user.
- A plan or a proposal goes in a `## Proposed` section of the page it affects, never worded as if it exists.

## Citation

- End the paragraph, list item or table row with a footnote, and define it on the same page, with a blank line between definitions, with the citation given above, copied exactly: `[^1]: Stated by Ada Lovelace <ada@example.com>, 2026-12-18`.
- This holds inside a list or table too, even one whose items carry no footnotes: a footnote above them covers them, and it cites something else.
- Add ` (uncertain)` at the end when the user hedges, with words such as "I think", "probably", "as far as I remember" or "not sure": `[^2]: Stated by Ada Lovelace <ada@example.com>, 2026-12-18 (uncertain)`. Leave the hedge out of the claim itself. When only one of several claims is hedged, mark only that one.
- Never add a hedge the user didn't make.

## When claims disagree

A stated claim outranks a written source, and a newer stated claim outranks an older one. So this claim wins:

- Replace the claims it contradicts, on every page that makes them. Leave a source's own summary page as it is, since it reports what the source says.
- If a claim it contradicts was stated today too, nothing settles it. Leave the existing claim as it is and record the conflict as a todo in a `## Conflicts` section of that page: `- [ ] Conflict: Ada Lovelace says X; Grace Hopper says Y`. If the same person stated both, the new claim corrects the old one: replace it.
- If it settles a todo under `## Conflicts`, mark that todo done: `- [x]`.

## Pages

- Every page is a file directly in `pages/`, whatever its kind.
- Names are unique across the wiki, ignoring case.
- A new page's file name is its page kind's abbreviation, a hyphen and its title, such as `ent-Payments.md`. Its heading is the title alone: `# Payments`.
- Link to the file name and show the title: `[Payments](ent-Payments.md)`, or `[Payments API](<ent-Payments API.md>)` when the name has spaces. A `parent` is the bare page name: `parent: ent-Payments`.
- A new page needs a `description`, and a `parent` or a link from another page.
