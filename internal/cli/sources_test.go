package cli_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSourcesListsEditsAndRemoves(t *testing.T) {
	env(t)
	dir := newWiki(t, "w")
	up := upstream(t, "payments", map[string]string{"a.md": "a\n"})
	mustRun(t, "add", "git", remote(up), "--wiki", dir, "--every", "4w", "--proposed", "--yes", "--name", "RFC")
	page := filepath.Join(dir, "summary", "sum-RFC.md")

	out := mustRun(t, "sources", "--wiki", dir)
	for _, want := range []string{"sum-RFC", "git", remote(up), "4w", "proposed", today()} {
		if !strings.Contains(out, want) {
			t.Errorf("sources missing %q:\n%s", want, out)
		}
	}

	// Pretend a.md was ingested, then mark the source shipped.
	write(t, page, strings.Replace(read(t, page), "ingested: {}", "ingested:\n  a.md: abc", 1))
	git(t, dir, "commit", "-qam", "ingest")
	mustRun(t, "sources", "edit", "sum-rfc", "--wiki", dir, "--shipped", "--every", "7d", "--target", remote(up)+"//a.md")
	got := read(t, page)
	for _, want := range []string{"proposed: false\n", "ingested: {}\n", "interval: 7d\n", "target: " + remote(up) + "//a.md\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("edited page missing %q:\n%s", want, got)
		}
	}
	if git(t, dir, "status", "--porcelain") != "" || !strings.Contains(git(t, dir, "log", "-1", "--format=%s"), "edit | sum-RFC") {
		t.Error("edit didn't commit")
	}
	if _, err := run(t, "sources", "edit", "sum-RFC", "--wiki", dir, "--every", "soon"); err == nil {
		t.Error("a bad interval was accepted")
	}
	before := commitCount(t, dir)
	if out, err := run(t, "sources", "edit", "sum-RFC", "--wiki", dir); err == nil || !strings.Contains(out, "missing") {
		t.Errorf("edit with nothing to change: want a missing error, got %v:\n%s", err, out)
	}
	if commitCount(t, dir) != before || git(t, dir, "status", "--porcelain") != "" {
		t.Error("edit with nothing to change changed the wiki")
	}

	// A page citing it blocks removal, listing where.
	write(t, filepath.Join(dir, "entity", "ent-Ledger.md"), "---\nkind: entity\nparent: \"[[sum-RFC|RFC]]\"\n---\n\nLedgers post.[^1]\n\n[^1]: [[sum-RFC|RFC]]\n")
	git(t, dir, "add", "--all")
	git(t, dir, "commit", "-qm", "cite")
	out, err := run(t, "sources", "remove", "sum-RFC", "--wiki", dir)
	if err == nil || !strings.Contains(out, "entity/ent-Ledger.md:3") || !strings.Contains(out, "entity/ent-Ledger.md:8") {
		t.Fatalf("remove of a cited source: want a failure listing both links, got %v:\n%s", err, out)
	}
	if _, err := os.Stat(page); err != nil {
		t.Fatal("failed remove deleted the page")
	}

	before = commitCount(t, dir)
	mustRun(t, "sources", "remove", "sum-RFC", "--wiki", dir, "--force")
	for _, p := range []string{page, filepath.Join(dir, "raw", "sum-rfc")} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("%s still exists", p)
		}
	}
	if commitCount(t, dir) == before || git(t, dir, "status", "--porcelain") != "" {
		t.Error("remove didn't make one clean commit")
	}
	if inHead(t, dir, "raw/sum-rfc") != "" || inHead(t, dir, "summary/sum-RFC.md") != "" {
		t.Error("removed files are still in HEAD")
	}
	if out, err := run(t, "lint", "--wiki", dir); err == nil || !strings.Contains(out, "broken link [[sum-RFC]]") {
		t.Errorf("lint after a forced remove: want broken links, got %v:\n%s", err, out)
	}
}
