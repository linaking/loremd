package wiki_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/linaking/loremd/internal/wiki"
)

// lint gives the problems, then the known uncited claims, one per line.
func lint(t *testing.T, w *wiki.Wiki) string {
	t.Helper()
	problems, known, err := w.Lint()
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for _, p := range append(problems, known...) {
		b.WriteString(p.String() + "\n")
	}
	return b.String()
}

func TestLintReportsEachProblemWithFileAndLine(t *testing.T) {
	w := testWiki(t)
	pages := map[string]string{
		"summary/sum-RFC 12.md": "---\nkind: summary\nproposed: true\n---\n\n# RFC 12\n\nProposes backoff.[^1]\n\n[^1]: [[sum-RFC 12|RFC 12]]\n",
		// run.md was deleted upstream and is pending, so citing it is fine.
		"summary/sum-Ops runbook.md": "---\nkind: summary\nproposed: false\nraw: raw/ops-runbook\ningested:\n  run.md: 3f9c2e1a0b4d\n---\n",
		// A clean page: every kind of claim cited, every citation form accepted.
		"entity/ent-Payments.md": `---
kind: entity
description: Moves money.
---

# Payments

The service retries failed jobs three times.[^1] See [[ent-ledger|the ledger]].

- Runs in ` + "`us-east-1`" + `.[^2]
- [x] Settle the retry count
- [[ent-Ledger#History|Ledger]]
- ![[diagram.png]]

| Field | Value |
|---|---|
| Region | us-east-1 [^3] |
| Store | [[ent-Ledger\|Ledger]] [^3] |
| [[ent-Ledger\|Ledger]] | [[sum-RFC 12|RFC 12]] |

` + "```" + `
not a claim, nor a link: [[Nowhere]]
` + "```" + `

## Proposed

Retries will back off exponentially.[^4]

[^1]: [[sum-Ops runbook|Ops runbook]], raw/ops-runbook/run.md:90 (inferred)
[^2]: Stated by Ada Lovelace <ada@example.com>, 2026-12-18 (uncertain)
[^3]: [[folder/sum-ops runbook|runbook]] (ambiguous)
[^4]: [[sum-RFC 12|RFC 12]]
`,
		"entity/ent-Ledger.md": `---
kind: entity
parent: "[[ent-Payments|Payments]]"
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

[^1]: [[sum-RFC 12|RFC 12]]
[^2]: [[ent-Payments|Payments]]
[^3]: RFC 12 says so
[^4]: Stated by Ada <ada@example.com>, 2026-13-45
[^5]: Stated by Ada <ada@example.com>, 2026-12-18
`,
		"concept/ent-payments.md": "---\nkind: concept\n---\n",
		"con-Orphan.md":           "---\nkind: concept\n---\n",
		"con-Gone parent.md":      "---\nkind: concept\nparent: \"[[Gone]]\"\n---\n",
		"con-Unquoted.md":         "---\nkind: concept\nparent: [[ent-Payments|Payments]]\n---\n",
	}
	for name, content := range pages {
		put(t, filepath.Join(w.Root, name), content)
	}

	want := `con-Gone parent.md:1: orphan page: no other page links to [[con-Gone parent]] and it has no parent
con-Gone parent.md:3: missing parent [[Gone]]: no page has that name
con-Orphan.md:1: orphan page: no other page links to [[con-Orphan]] and it has no parent
con-Unquoted.md:1: orphan page: no other page links to [[con-Unquoted]] and it has no parent
con-Unquoted.md:3: parent must be a quoted wikilink, like parent: "[[ent-Payments|Payments]]"
concept/ent-payments.md:1: page name "ent-payments" clashes, ignoring case, with entity/ent-Payments.md
concept/ent-payments.md:1: page name "ent-payments" must be "con-" and then a title, since its page kind is concept
entity/ent-Ledger.md:6: claim has no footnote
entity/ent-Ledger.md:9: claim has no footnote
entity/ent-Ledger.md:13: claim has no footnote
entity/ent-Ledger.md:15: footnote [^9] has no definition
entity/ent-Ledger.md:17: claim cites proposed source [[sum-RFC 12]] outside the page's ## Proposed section
entity/ent-Ledger.md:25: broken link [[No such page]]: no page has that name
entity/ent-Ledger.md:32: footnote [^2] cites [[ent-Payments]], which isn't a summary page
entity/ent-Ledger.md:33: footnote [^3] isn't a citation: want "[[sum-Title|Title]]" with an optional ", raw/<file>:<line>", or "Stated by Name <email>, YYYY-MM-DD", then an optional (inferred), (ambiguous) or (uncertain)
entity/ent-Ledger.md:34: footnote [^4]: 2026-13-45 isn't a date
entity/ent-Payments.md:1: page name "ent-Payments" clashes, ignoring case, with concept/ent-payments.md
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

func TestLintCitationCoverage(t *testing.T) {
	w := testWiki(t)
	pages := map[string]string{
		// A summary page's source covers it, but a footnote on it is still checked.
		"summary/sum-RFC 12.md": "---\nkind: summary\nproposed: false\n---\n\n# RFC 12\n\nProposes backoff.\n\n- Three retries\n\nBroken.[^9]\n",
		"entity/ent-Payments.md": `---
kind: entity
---

# Payments [^1]

Uncited under a cited heading.

Regions:[^1]

- us-east-1
  - zone a
- eu-west-1

Zones:[^1]
| Region | Zone |
|---|---|
| us-east-1 | a |

Uncited intro:

- uncited item

| A | B |
|---|---|
| uncited row | x |

- Retries:[^1]
  - three times
    - then gives up
- uncited sibling

Cited, but not directly above.[^1]


- two blank lines away

Cited.[^1]

Uncited, in between.

- below the uncited paragraph

[^1]: [[sum-RFC 12|RFC 12]]
`,
	}
	for name, content := range pages {
		put(t, filepath.Join(w.Root, name), content)
	}
	want := `entity/ent-Payments.md:1: orphan page: no other page links to [[ent-Payments]] and it has no parent
entity/ent-Payments.md:7: claim has no footnote
entity/ent-Payments.md:20: claim has no footnote
entity/ent-Payments.md:22: claim has no footnote
entity/ent-Payments.md:26: claim has no footnote
entity/ent-Payments.md:31: claim has no footnote
entity/ent-Payments.md:36: claim has no footnote
entity/ent-Payments.md:40: claim has no footnote
entity/ent-Payments.md:42: claim has no footnote
summary/sum-RFC 12.md:12: footnote [^9] has no definition
`
	if got := lint(t, w); got != want {
		t.Errorf("lint:\n%s\nwant:\n%s", got, want)
	}
}

func TestKnownUncitedClaims(t *testing.T) {
	w := testWiki(t)
	page := filepath.Join(w.Root, "ovr-Payments.md")
	put(t, page, "---\nkind: overview\n---\n\nSame text.\n\nSame text.\n\nOther text.\n")
	n, err := w.RecordUncited()
	if err != nil || n != 3 {
		t.Fatalf("RecordUncited: %d, %v; want 3 entries, one per claim", n, err)
	}
	file := filepath.Join(w.Root, wiki.UncitedFile)
	recorded := get(t, file)
	if _, err := w.RecordUncited(); err == nil || get(t, file) != recorded {
		t.Fatalf("a second RecordUncited succeeded or changed the file: %v", err)
	}
	want := `ovr-Payments.md:1: orphan page: no other page links to [[ovr-Payments]] and it has no parent
ovr-Payments.md:5: known uncited claim
ovr-Payments.md:7: known uncited claim
ovr-Payments.md:9: known uncited claim
`
	if got := lint(t, w); got != want {
		t.Errorf("lint:\n%s\nwant:\n%s", got, want)
	}

	// Rewrapping isn't editing; a new copy of a recorded claim, or an edit, needs a citation.
	put(t, page, "---\nkind: overview\n---\n\nSame\ntext.\n\nSame text.\n\nSame text.\n\nOther text, edited.\n")
	want = `ovr-Payments.md:1: orphan page: no other page links to [[ovr-Payments]] and it has no parent
ovr-Payments.md:10: claim has no footnote
ovr-Payments.md:12: claim has no footnote
ovr-Payments.md:5: known uncited claim
ovr-Payments.md:8: known uncited claim
`
	if got := lint(t, w); got != want {
		t.Errorf("lint:\n%s\nwant:\n%s", got, want)
	}

	// Prune keeps only what lint matched, and removes the file once it's empty.
	put(t, page, "---\nkind: overview\n---\n\nSame text.\n\nOther text.[^1]\n\n[^1]: Stated by Ada <ada@example.com>, 2026-12-18\n")
	_, known, err := w.Lint()
	if err != nil {
		t.Fatal(err)
	}
	if err := w.PruneUncited(known); err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(get(t, file), " ovr-Payments\n"); got != 1 {
		t.Errorf("want 1 entry left, got %d:\n%s", got, get(t, file))
	}
	put(t, page, "---\nkind: overview\n---\n")
	if _, known, err = w.Lint(); err != nil {
		t.Fatal(err)
	}
	if err := w.PruneUncited(known); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Errorf("want %s removed once empty, got %v", wiki.UncitedFile, err)
	}
}
