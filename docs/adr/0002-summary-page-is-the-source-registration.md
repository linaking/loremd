# The summary page is the source's registration

Every source has exactly one summary page, the page other pages cite. In loremd that page is also where the source is registered. Its frontmatter holds the source's definition (connector, target, refresh interval, proposed or shipped) and its pull record. No separate registry file exists.

We chose this so that a source and its record can never drift apart. Adding a source means creating its summary page, and removing it means deleting that page. "Is this source still cited?" becomes "does any page link to its summary page?", which needs no extra bookkeeping. It also keeps a wiki self-describing in plain files: open a source's page in any editor and you see both what it says and where it comes from.

## Considered Options

- **A registry file** listing every source and what was last fetched from it, separate from the pages. It's easy to read in one place, but it duplicates the page-per-source structure, has to be kept in step with it, and a stale entry silently points at nothing.

## Consequences

- Listing or editing sources means reading and writing summary page frontmatter.
- Summary page names must be unique among all pages. A name starts with its page kind's abbreviation, so a source can share its title with a page of another kind. When the name is taken, the CLI asks for a different title and never adds a suffix of its own.
