package cli_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// identity sets who states claims in the wiki at dir.
func identity(t *testing.T, dir string) {
	t.Helper()
	git(t, dir, "config", "user.name", "Ada Lovelace")
	git(t, dir, "config", "user.email", "ada@example.com")
}

// inOrder fails unless doc holds every want, in order.
func inOrder(t *testing.T, doc string, wants ...string) {
	t.Helper()
	at := 0
	for _, want := range wants {
		i := strings.Index(doc[at:], want)
		if i < 0 {
			t.Fatalf("missing, or out of order: %q in\n%s", want, doc)
		}
		at += i + len(want)
	}
}

func TestState(t *testing.T) {
	env(t)
	dir := ledgerWiki(t)
	lock, page := filepath.Join(dir, ".loremd", "lock"), filepath.Join(dir, "pages", "ent-Ledger.md")
	const claim = "I think ledgers\nsettle nightly"

	// Without a git identity the claim has no one to cite, and no session opens.
	if out, err := run(t, "state", claim, "--wiki", dir); err == nil || !strings.Contains(out, "user.name") || exists(lock) {
		t.Fatalf("stated without an identity: %v\n%s", err, out)
	}
	identity(t, dir)
	if out, err := run(t, "state", " ", "--wiki", dir); err == nil || exists(lock) {
		t.Fatalf("stated an empty claim:\n%s", out)
	}

	// Print mode opens a session, and commit closes it.
	cite := "Stated by Ada Lovelace <ada@example.com>, " + time.Now().Format("2006-01-02")
	printed := mustRun(t, "state", claim, "--wiki", dir)
	inOrder(t, printed, "# Rules\n", "# Page kinds\n", "# Schema\n", "# Stated claim\n", "Citation: `"+cite+"`\n", claim, "# Instructions: state\n", "loremd commit --wiki '"+dir+"'", "(uncertain)")
	if out, err := run(t, "state", "Another.", "--wiki", dir); err == nil || !strings.Contains(out, "a session is open") {
		t.Errorf("a second state should fail and say a session is open: %v\n%s", err, out)
	}
	stated := strings.Replace(ledgerPage, "\n[^1]:", "\nLedgers settle nightly.[^2]\n\n[^2]: "+cite+" (uncertain)\n\n[^1]:", 1)
	write(t, page, stated)
	mustRun(t, "commit", "--wiki", dir)
	if log := read(t, filepath.Join(dir, "log.md")); !strings.HasSuffix(log, "] state | I think ledgers settle nightly\n\n- updated [Ledger](pages/ent-Ledger.md)\n") || exists(lock) {
		t.Errorf("session not closed with a log entry:\n%s", log)
	}
	clean(t, dir)

	// Abandoning one says nothing about a batch.
	mustRun(t, "state", claim, "--wiki", dir)
	if out := mustRun(t, "commit", "--abort", "--wiki", dir); strings.Contains(out, "pending") || exists(lock) {
		t.Errorf("abort:\n%s", out)
	}

	// Run mode gives the agent the same document and commits what it wrote.
	write(t, page, ledgerPage)
	mustRun(t, "commit", "--wiki", dir)
	doc := useAgent(t, "cat > \"$LOREMD_WIKI/pages/ent-Ledger.md\" <<'EOF'\n"+stated+"EOF")
	if out := mustRun(t, "state", claim, "--wiki", dir); read(t, doc) != printed || !strings.Contains(out, "updated ent-Ledger") || exists(lock) {
		t.Errorf("run mode:\n%s\nthe agent got:\n%s", out, read(t, doc))
	}
	if read(t, page) != stated {
		t.Errorf("page:\n%s", read(t, page))
	}
	clean(t, dir)

	// Print mode wins over a configured agent.
	os.Remove(doc)
	if out := mustRun(t, "state", claim, "--print", "--wiki", dir); out != printed || exists(doc) {
		t.Errorf("--print ran the agent, or printed something else:\n%s", out)
	}
	mustRun(t, "commit", "--abort", "--wiki", dir)

	// A failing agent leaves no lock behind.
	useAgent(t, "exit 3")
	if out, err := run(t, "state", claim, "--wiki", dir); err == nil || strings.Contains(out, "pending") || exists(lock) {
		t.Errorf("failed agent: %v\n%s", err, out)
	}
}

func TestLintHealthCheck(t *testing.T) {
	env(t)
	dir := ledgerWiki(t)
	lock := filepath.Join(dir, ".loremd", "lock")

	if _, err := run(t, "lint", "--print", "--wiki", dir); err == nil {
		t.Error("--print without --llm succeeded")
	}
	printed := mustRun(t, "lint", "--llm", "--wiki", dir)
	inOrder(t, printed, "# Rules\n", "# Page kinds\n", "# Schema\n", "# Lint\n", "found no problems", "# Instructions: lint\n", "**Contradictions:**", "**Stale claims:**", "**Missing cross-references:**")
	if exists(lock) {
		t.Error("the health check opened a session")
	}

	doc := useAgent(t, "printf '\\033## Contradictions\\n'")
	if out := mustRun(t, "lint", "--llm", "--print", "--wiki", dir); out != printed || exists(doc) {
		t.Errorf("--print ran the agent, or printed something else:\n%s", out)
	}
	if mustRun(t, "lint", "--wiki", dir); exists(doc) {
		t.Error("lint without --llm ran the agent")
	}
	out := mustRun(t, "lint", "--llm", "--wiki", dir)
	inOrder(t, out, "No problems found.\n", "\n## Contradictions\n")
	if read(t, doc) != printed || strings.Contains(out, "\x1b") {
		t.Errorf("output %q; the agent got:\n%s", out, read(t, doc))
	}

	// Problems don't stop the health check, but they still fail the command.
	write(t, filepath.Join(dir, "pages", "ent-Orphan.md"), "---\nkind: entity\n---\n")
	out, err := run(t, "lint", "--llm", "--wiki", dir)
	if err == nil || !strings.Contains(err.Error(), "1 problem") {
		t.Errorf("want the deterministic problem to fail the command, got %v", err)
	}
	inOrder(t, out, "pages/ent-Orphan.md:1: orphan page", "## Contradictions")
	inOrder(t, read(t, doc), "found 1 problem(s):\n", "- pages/ent-Orphan.md:1: orphan page", "# Instructions: lint\n")

	useAgent(t, "echo please log in; exit 1")
	if out, err := run(t, "lint", "--llm", "--wiki", dir); err == nil || !strings.Contains(out, "please log in") {
		t.Errorf("a failed agent's message is lost: %v\n%s", err, out)
	}
}
