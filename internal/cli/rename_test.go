package cli_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// renameWiki has a source, a page citing it and one of the source's pages, with
// an ignored raw file that a pull had force-added.
func renameWiki(t *testing.T) string {
	t.Helper()
	env(t)
	dir := newWiki(t, "w")
	up := upstream(t, "payments", map[string]string{"a.md": "a\n", ".gitignore": "*.log\n"})
	mustRun(t, "add", "git", remote(up), "--wiki", dir, "--every", "4w", "--yes", "--name", "RFC")
	sum := filepath.Join(dir, "pages", "sum-RFC.md")
	write(t, sum, strings.Replace(read(t, sum), "ingested: {}", "ingested:\n  a.md: abc", 1)+
		"\n## Note\n\nSee [Ledger](ent-Ledger.md).\n")
	write(t, filepath.Join(dir, "pages", "ent-Ledger.md"), `---
kind: entity
parent: sum-RFC
description: "Posts, per [RFC](sum-RFC.md)"
---

# Ledger

Ledgers post.[^1]

| a |
|---|
| [RFC](SUM-rfc.md#Note) and [the old one](./sum-RFC.md) [^1] |

Uncited, see [x](sum-RFC.md).

Code: `+"`[x](sum-RFC.md)`"+`

`+"```"+`
[x](sum-RFC.md)
`+"```"+`

[^1]: Source: [RFC](sum-RFC.md), raw/sum-rfc/a.md:1
`)
	mustRun(t, "lint", "--record-uncited", "--wiki", dir) // commits the pages too
	write(t, filepath.Join(dir, "raw", "sum-rfc", "b.log"), "b\n")
	git(t, dir, "add", "--force", "raw/sum-rfc/b.log")
	git(t, dir, "commit", "-qm", "ignored raw file")
	return dir
}

func TestRenameASource(t *testing.T) {
	dir := renameWiki(t)
	before := commitCount(t, dir)
	mustRun(t, "rename", "SUM-rfc", `The "new" RFC`, "--wiki", dir)

	ledger := read(t, filepath.Join(dir, "pages", "ent-Ledger.md"))
	name := `sum-The "new" RFC`
	for _, want := range []string{
		`[The "new" RFC](<` + name + `.md#Note>)`,
		"[the old one](<./" + name + ".md>)",
		"Uncited, see [x](<" + name + ".md>).",
		"`[x](sum-RFC.md)`",
		"```\n[x](sum-RFC.md)\n```",
		`[^1]: Source: [The "new" RFC](<` + name + `.md>), raw/sum-the-new-rfc/a.md:1`,
	} {
		if !strings.Contains(ledger, want) {
			t.Errorf("page missing %q:\n%s", want, ledger)
		}
	}
	sum := read(t, filepath.Join(dir, "pages", name+".md"))
	for _, want := range []string{"raw: raw/sum-the-new-rfc\n", "a.md: abc", "pull_record:", "\n# The \"new\" RFC\n"} {
		if !strings.Contains(sum, want) {
			t.Errorf("summary page missing %q:\n%s", want, sum)
		}
	}
	for _, f := range []string{"a.md", "b.log"} {
		if inHead(t, dir, "raw/sum-the-new-rfc/"+f) == "" || inHead(t, dir, "raw/sum-rfc/"+f) != "" {
			t.Errorf("%s didn't move in HEAD", f)
		}
	}
	if !strings.Contains(read(t, filepath.Join(dir, "index.md")), `Posts, per [The "new" RFC](<pages/`+name) {
		t.Error("index.md kept the old link")
	}
	mustRun(t, "lint", "--wiki", dir) // nothing new, so the known claim was re-keyed
	if git(t, dir, "status", "--porcelain") != "" || commitCount(t, dir) == before ||
		!strings.Contains(git(t, dir, "log", "-1", "--format=%s"), "rename | sum-RFC to "+name) ||
		!strings.Contains(read(t, filepath.Join(dir, "log.md")), "rename | sum-RFC") {
		t.Error("rename didn't make one clean commit with a log entry")
	}

	// Case only: the same raw folder stays.
	mustRun(t, "rename", name, `the "new" rfc`, "--wiki", dir)
	if inHead(t, dir, `pages/sum-the "new" rfc.md`) == "" || inHead(t, dir, "pages/"+name+".md") != "" {
		t.Error("a change of case wasn't committed")
	}
	mustRun(t, "lint", "--wiki", dir)
}

func TestRefusedOrFailedRenameChangesNothing(t *testing.T) {
	dir := renameWiki(t)
	// Another source names a raw folder that doesn't exist yet.
	write(t, filepath.Join(dir, "pages", "sum-Other.md"), "---\nkind: summary\nraw: raw/sum-later\n---\n")
	git(t, dir, "add", "--all")
	git(t, dir, "commit", "-qm", "other")
	head := git(t, dir, "rev-parse", "HEAD")
	unchanged := func(what string) {
		t.Helper()
		if git(t, dir, "rev-parse", "HEAD") != head || git(t, dir, "status", "--porcelain") != "" ||
			read(t, filepath.Join(dir, "raw", "sum-rfc", "b.log")) != "b\n" {
			t.Errorf("%s changed the wiki:\n%s", what, git(t, dir, "status", "--porcelain"))
		}
	}
	for _, args := range [][]string{
		{"sum-RFC", "Other"}, {"sum-RFC", "Later"}, {"sum-RFC", "a/b"}, {"sum-RFC", "RFC"},
		{"sum-nope", "X"}, {"sum-RFC"},
	} {
		if _, err := run(t, append([]string{"rename", "--wiki", dir}, args...)...); err == nil {
			t.Errorf("rename %v was accepted", args)
		}
		unchanged(strings.Join(args, " "))
	}

	hook := filepath.Join(dir, ".git", "hooks", "pre-commit")
	write(t, hook, "#!/bin/sh\nexit 1\n")
	if err := os.Chmod(hook, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := run(t, "rename", "sum-RFC", "Next", "--wiki", dir); err == nil {
		t.Fatal("rename succeeded though the commit failed")
	}
	unchanged("a failed commit")

	write(t, filepath.Join(dir, "schema.md"), "edited\n")
	if out, err := run(t, "rename", "sum-RFC", "Next", "--wiki", dir); err == nil || !strings.Contains(out, "uncommitted") {
		t.Errorf("rename with uncommitted changes: %v:\n%s", err, out)
	}
}
