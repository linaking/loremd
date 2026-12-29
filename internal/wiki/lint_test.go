package wiki_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/linaking/loremd/v2/internal/wiki"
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
		"pages/sum-RFC 12.md": "---\nkind: summary\nproposed: true\n---\n\n# RFC 12\n\nProposes backoff.[^1]\n\n[^1]: Source: [RFC 12](<sum-RFC 12.md>)\n",
		// run.md was deleted upstream and is pending, so citing it is fine.
		"pages/sum-Ops runbook.md": "---\nkind: summary\nproposed: false\nraw: raw/ops-runbook\ningested:\n  run.md: 3f9c2e1a0b4d\n---\n",
		// A clean page: every kind of claim cited, every citation form accepted.
		"pages/ent-Payments.md": `---
kind: entity
description: Moves money.
---

# Payments

The service retries failed jobs three times.[^1] See [the ledger](ent-ledger.md).

- Runs in ` + "`us-east-1`" + `.[^2]
- [x] Settle the retry count
- [Ledger](ent-Ledger.md#history)
- ![diagram.png](diagram.png)

| Field | Value |
|---|---|
| Region | us-east-1 [^3] |
| Store | [Ledger](ent-Ledger.md) [^3] |
| [Ledger](ent-Ledger.md) | [RFC 12](<sum-RFC 12.md>) |

` + "```" + `
not a claim, nor a link: [Nowhere](Nowhere.md)
` + "```" + `

## Proposed

Retries will back off exponentially.[^4]

[^1]: Source: [Ops runbook](<sum-Ops runbook.md>), raw/ops-runbook/run.md:90 (inferred)

[^2]: Stated by Ada Lovelace <ada@example.com>, 2026-12-18 (uncertain)

[^3]: Source: [runbook](<sum-ops runbook.md>) (ambiguous)

[^4]: Source: [RFC 12](<sum-RFC 12.md>)
`,
		"pages/ent-Ledger.md": `---
kind: entity
parent: ent-Payments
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

Broken [No such page](<No such page.md>).[^5]

## Proposed

Fine here.[^1]

[^1]: Source: [RFC 12](<sum-RFC 12.md>)

[^2]: Source: [Payments](ent-Payments.md)

[^3]: RFC 12 says so

[^4]: Stated by Ada <ada@example.com>, 2026-13-45
[^5]: Stated by Ada <ada@example.com>, 2026-12-18
`,
		"pages/ent-payments.md":    "---\nkind: concept\n---\n",
		"pages/con-Orphan.md":      "---\nkind: concept\n---\n",
		"pages/con-Gone parent.md": "---\nkind: concept\nparent: Gone\n---\n",
		"pages/con-Unquoted.md":    "---\nkind: concept\nparent: [ent-Payments]\n---\n",
	}
	for name, content := range pages {
		put(t, filepath.Join(w.Root, name), content)
	}

	want := `pages/con-Gone parent.md:1: orphan page: no other page links to con-Gone parent and it has no parent
pages/con-Gone parent.md:3: missing parent Gone: no page has that name
pages/con-Orphan.md:1: orphan page: no other page links to con-Orphan and it has no parent
pages/con-Unquoted.md:1: orphan page: no other page links to con-Unquoted and it has no parent
pages/con-Unquoted.md:3: parent must be the parent page's name, like parent: ent-Payments
pages/ent-Ledger.md:6: claim has no footnote
pages/ent-Ledger.md:9: claim has no footnote
pages/ent-Ledger.md:13: claim has no footnote
pages/ent-Ledger.md:15: footnote [^9] has no definition
pages/ent-Ledger.md:17: claim cites proposed source sum-RFC 12 outside the page's ## Proposed section
pages/ent-Ledger.md:25: broken link to No such page: no page has that name
pages/ent-Ledger.md:33: footnote [^2] cites ent-Payments, which isn't a summary page
pages/ent-Ledger.md:35: footnote [^3] isn't a citation: want "Source: [Title](sum-Title.md)" with an optional ", raw/<file>:<line>", or "Stated by Name <email>, YYYY-MM-DD", then an optional (inferred), (ambiguous) or (uncertain)
pages/ent-Ledger.md:37: footnote [^4]: 2026-13-45 isn't a date
pages/ent-Ledger.md:38: footnote definitions need a blank line between them
pages/ent-Payments.md:1: page name "ent-Payments" clashes, ignoring case, with pages/ent-payments.md
pages/ent-payments.md:1: page name "ent-payments" clashes, ignoring case, with pages/ent-Payments.md
pages/ent-payments.md:1: page name "ent-payments" must be "con-" and then a title, since its page kind is concept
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
		"pages/sum-RFC 12.md": "---\nkind: summary\nproposed: false\n---\n\n# RFC 12\n\nProposes backoff.\n\n- Three retries\n\nBroken.[^9]\n",
		"pages/ent-Payments.md": `---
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

[^1]: Source: [RFC 12](<sum-RFC 12.md>)
`,
	}
	for name, content := range pages {
		put(t, filepath.Join(w.Root, name), content)
	}
	want := `pages/ent-Payments.md:1: orphan page: no other page links to ent-Payments and it has no parent
pages/ent-Payments.md:7: claim has no footnote
pages/ent-Payments.md:20: claim has no footnote
pages/ent-Payments.md:22: claim has no footnote
pages/ent-Payments.md:26: claim has no footnote
pages/ent-Payments.md:31: claim has no footnote
pages/ent-Payments.md:36: claim has no footnote
pages/ent-Payments.md:40: claim has no footnote
pages/ent-Payments.md:42: claim has no footnote
pages/sum-RFC 12.md:12: footnote [^9] has no definition
`
	if got := lint(t, w); got != want {
		t.Errorf("lint:\n%s\nwant:\n%s", got, want)
	}
}

func TestKnownUncitedClaims(t *testing.T) {
	w := testWiki(t)
	page := filepath.Join(w.Root, "pages", "ovr-Payments.md")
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
	want := `pages/ovr-Payments.md:1: orphan page: no other page links to ovr-Payments and it has no parent
pages/ovr-Payments.md:5: known uncited claim
pages/ovr-Payments.md:7: known uncited claim
pages/ovr-Payments.md:9: known uncited claim
`
	if got := lint(t, w); got != want {
		t.Errorf("lint:\n%s\nwant:\n%s", got, want)
	}

	// Rewrapping isn't editing; a new copy of a recorded claim, or an edit, needs a citation.
	put(t, page, "---\nkind: overview\n---\n\nSame\ntext.\n\nSame text.\n\nSame text.\n\nOther text, edited.\n")
	want = `pages/ovr-Payments.md:1: orphan page: no other page links to ovr-Payments and it has no parent
pages/ovr-Payments.md:10: claim has no footnote
pages/ovr-Payments.md:12: claim has no footnote
pages/ovr-Payments.md:5: known uncited claim
pages/ovr-Payments.md:8: known uncited claim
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

// A link GitHub wouldn't follow is reported, not silently read as text.
func TestLintReportsLinksThatDontRender(t *testing.T) {
	w := testWiki(t)
	put(t, filepath.Join(w.Root, "pages", "sum-RFC 12.md"), "---\nkind: summary\n---\n\n[A](sum-RFC 12.md) [B](<sum-RFC 12>) [[sum-RFC 12]] [C](<sum-RFC 12.md#top> \"t\") [D](https://x.test/y.md) [E](../README.md)\n")
	want := `pages/sum-RFC 12.md:5: [[sum-RFC 12]] is a wikilink: write a Markdown link, like [Title](file.md)
pages/sum-RFC 12.md:5: link to "sum-RFC 12" needs the file name, ending in .md
pages/sum-RFC 12.md:5: link to "sum-RFC 12.md" has spaces, so write it as (<sum-RFC 12.md>)
`
	if got := lint(t, w); got != want {
		t.Errorf("lint:\n%s\nwant:\n%s", got, want)
	}
}
