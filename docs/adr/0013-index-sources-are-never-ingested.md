# A link index is a source that's never ingested

An [llms.txt](https://llmstxt.org/) lists a whole documentation site. Ingesting every page it links to would cost much and go stale, and ingesting the list itself would put claims in the wiki that only say a page exists. So a `url` source can be marked `index: true`: it's registered and pulled like any source, and ingest skips it. A query the pages can't answer follows its links with `loremd fetch` and asks to add the page that covers the gap. That page then becomes an ordinary source.

The query never answers from the fetched page, so every claim a user sees is still backed by a source in the wiki.

The mark is set when the source is added, not worked out from the file name, because an index needn't be called `llms.txt`.

`loremd fetch` exists because the default agent command allows only `loremd`. It requests only a host that a `url` source of the wiki is on and that a person approved on this machine ([ADR 0012](0012-url-sources-are-built-in-and-approved-per-host.md)), and it changes nothing.

## Consequences

- An index source has raw files that stay pending for good.
- Its summary page holds no summary, only a one-line description, taken from the index on its first pull unless `add --description` gave one.
- An agent that reads the wiki's files without running `loremd query` never learns of the indexes.
- An outdated answer isn't a gap, so it follows no index.
