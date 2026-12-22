package wiki_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/linaking/loremd/internal/wiki"
)

func lint(t *testing.T, w *wiki.Wiki) string {
	t.Helper()
	problems, err := w.Lint()
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for _, p := range problems {
		b.WriteString(p.String() + "\n")
	}
	return b.String()
}

func TestLintReportsEachProblemWithFileAndLine(t *testing.T) {
	w := testWiki(t)
	pages := map[string]string{
		"summary/RFC 12.md": "---\nkind: summary\nproposed: true\n---\n\n# RFC 12\n\nProposes backoff.[^1]\n\n[^1]: [[RFC 12]]\n",
		// run.md was deleted upstream and is pending, so citing it is fine.
		"summary/Ops runbook.md": "---\nkind: summary\nproposed: false\nraw: raw/ops-runbook\ningested:\n  run.md: 3f9c2e1a0b4d\n---\n",
		// A clean page: every kind of claim cited, every citation form accepted.
		"entity/Payments.md": `---
kind: entity
description: Moves money.
---

# Payments

The service retries failed jobs three times.[^1] See [[ledger|the ledger]].

- Runs in ` + "`us-east-1`" + `.[^2]
- [x] Settle the retry count
- [[Ledger#History]]
- ![[diagram.png]]

| Field | Value |
|---|---|
| Region | us-east-1 [^3] |

` + "```" + `
not a claim, nor a link: [[Nowhere]]
` + "```" + `

## Proposed

Retries will back off exponentially.[^4]

[^1]: [[Ops runbook]], raw/ops-runbook/run.md:90 (inferred)
[^2]: Stated by Ada Lovelace <ada@example.com>, 2026-12-18 (uncertain)
[^3]: [[folder/ops runbook]] (ambiguous)
[^4]: [[RFC 12]]
`,
		"entity/Ledger.md": `---
kind: entity
parent: "[[Payments]]"
---

Uncited claim
over two lines.

- Uncited item

| A | B |
|---|---|
| uncited row | x |

Cites a missing footnote.[^9]

Proposed as built.[^1]

Cites a page that isn't a summary.[^2]

Bad citation.[^3]

Bad date.[^4]

Broken [[No such page]].[^5]

## Proposed

Fine here.[^1]

[^1]: [[RFC 12]]
[^2]: [[Payments]]
[^3]: RFC 12 says so
[^4]: Stated by Ada <ada@example.com>, 2026-13-45
[^5]: Stated by Ada <ada@example.com>, 2026-12-18
`,
		"concept/payments.md": "---\nkind: concept\n---\n",
		"Orphan.md":           "---\nkind: concept\n---\n",
		"Gone parent.md":      "---\nkind: concept\nparent: \"[[Gone]]\"\n---\n",
		"Unquoted.md":         "---\nkind: concept\nparent: [[Payments]]\n---\n",
	}
	for name, content := range pages {
		put(t, filepath.Join(w.Root, name), content)
	}

	want := `Gone parent.md:1: orphan page: no other page links to [[Gone parent]] and it has no parent
Gone parent.md:3: missing parent [[Gone]]: no page has that name
Orphan.md:1: orphan page: no other page links to [[Orphan]] and it has no parent
Unquoted.md:1: orphan page: no other page links to [[Unquoted]] and it has no parent
Unquoted.md:3: parent must be a quoted wikilink, like parent: "[[Payments]]"
concept/payments.md:1: page name "payments" clashes, ignoring case, with entity/Payments.md
entity/Ledger.md:6: claim has no footnote
entity/Ledger.md:9: claim has no footnote
entity/Ledger.md:13: claim has no footnote
entity/Ledger.md:15: footnote [^9] has no definition
entity/Ledger.md:17: claim cites proposed source [[RFC 12]] outside the page's ## Proposed section
entity/Ledger.md:25: broken link [[No such page]]: no page has that name
entity/Ledger.md:32: footnote [^2] cites [[Payments]], which isn't a summary page
entity/Ledger.md:33: footnote [^3] isn't a citation: want "[[Summary page]]" with an optional ", raw/<file>:<line>", or "Stated by Name <email>, YYYY-MM-DD", then an optional (inferred), (ambiguous) or (uncertain)
entity/Ledger.md:34: footnote [^4]: 2026-13-45 isn't a date
entity/Payments.md:1: page name "Payments" clashes, ignoring case, with concept/payments.md
`
	got := lint(t, w)
	if got != want {
		t.Errorf("lint:\n%s\nwant:\n%s", got, want)
	}
	for range 5 {
		if again := lint(t, w); again != got {
			t.Fatalf("lint isn't deterministic:\n%s\nthen:\n%s", got, again)
		}
	}
}
