//go:build linux || darwin

package cli_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAddOffersTheName(t *testing.T) {
	env(t)
	dir := newWiki(t, "w")
	up := upstream(t, "payments", map[string]string{"a.md": "a\n"})

	_, answer, wait := startCLI(t, "add", "git", remote(up), "--wiki", dir, "--once", "--proposed=false")
	answer("Page title", "\x15RFC\r")
	answer(`Add it as "sum-RFC"`, "y")
	wait()
	if !exists(filepath.Join(dir, "summary", "sum-RFC.md")) {
		t.Error("not added under the typed name")
	}
}

func TestFileOffersThePageKind(t *testing.T) {
	env(t)
	dir := ledgerWiki(t)
	useAgent(t, "cat <<'EOF'\n"+ledgerAnswer+"\nEOF")
	mustRun(t, "query", "How often?", "--wiki", dir)
	id := strings.TrimSuffix(filepath.Base(answers(t, dir)[0]), ".md")

	_, answer, wait := startCLI(t, "file", id, "--wiki", dir)
	answer("Page kind", "\x1b[A\r") // the kind above synthesis
	answer("Page title", "\r")
	wait()
	if pages, _ := filepath.Glob(filepath.Join(dir, "*", "*How often.md")); len(pages) != 1 || strings.Contains(pages[0], "synthesis") {
		t.Errorf("filed as %v, want one page of another kind", pages)
	}
}

func TestSourcesRemoveOffersToRemoveALinkedSource(t *testing.T) {
	env(t)
	dir := ledgerWiki(t)
	page := filepath.Join(dir, "summary", "sum-RFC.md")

	_, answer, _ := startCLI(t, "sources", "remove", "sum-RFC", "--wiki", dir)
	answer("Remove it anyway", "\r") // the default is no
	answer("not removed", "")
	if !exists(page) {
		t.Fatal("removed by default")
	}
	_, answer, wait := startCLI(t, "sources", "remove", "sum-RFC", "--wiki", dir)
	answer("Remove it anyway", "y")
	wait()
	if exists(page) {
		t.Error("not removed")
	}
}

func TestHeldLockCanBeRemovedFromThePrompt(t *testing.T) {
	env(t)
	dir := newWiki(t, "w")
	lock := filepath.Join(dir, ".loremd", "lock")
	held := "holder = \"bob@elsewhere\"\noperation = \"pull\"\n"
	write(t, lock, held)

	screen, answer, _ := startCLI(t, "pull", "--due", "--wiki", dir)
	answer("Remove the lock?", "\r") // the default is no
	answer("rerun with --force", "")
	if read(t, lock) != held || !strings.Contains(screen(), "locked by bob@elsewhere") {
		t.Fatalf("declined:\n%s", screen())
	}

	// Someone else takes the lock while the person decides.
	_, answer, _ = startCLI(t, "pull", "--due", "--wiki", dir)
	answer("Remove the lock?", "")
	other := strings.Replace(held, "bob", "eve", 1)
	write(t, lock, other)
	answer("", "y")
	answer("locked by eve@elsewhere", "")
	if read(t, lock) != other {
		t.Fatal("removed a lock nobody was asked about")
	}

	write(t, lock, held+"title = \"a claim\"\n")
	_, answer, wait := startCLI(t, "pull", "--due", "--wiki", dir)
	answer("A session is open, held by bob@elsewhere", "")
	answer("abandon that session?", "y")
	answer("Removed the lock held by bob@elsewhere", "")
	wait()
	if exists(lock) {
		t.Error("still locked")
	}
}

func TestLintOffersItsFlags(t *testing.T) {
	env(t)
	barePath(t)
	dir := newWiki(t, "w")
	write(t, filepath.Join(dir, "entity", "ent-A.md"), "---\nkind: entity\n---\n\n[[ent-B|B]] is old.\n")
	write(t, filepath.Join(dir, "entity", "ent-B.md"), "---\nkind: entity\n---\n\n[[ent-A|A]] is new.\n")
	uncited := filepath.Join(dir, "uncited.txt")

	// With no agent to run, recording is all there is; "Done" keeps lint's result.
	screen, answer, _ := startCLI(t, "lint", "--wiki", dir)
	answer("What next?", "\r")
	answer("lint found 2 problem(s)", "")
	if s := screen(); strings.Contains(s, "health check") || strings.Contains(s, "List the known") || exists(uncited) {
		t.Fatalf("offered what can't work, or recorded by default:\n%s", s)
	}
	_, answer, _ = startCLI(t, "lint", "--wiki", dir)
	answer("What next?", "\x03")
	answer("lint found 2 problem(s)", "")

	_, answer, wait := startCLI(t, "lint", "--wiki", dir)
	answer("What next?", down+"\r")
	wait()
	if !exists(uncited) {
		t.Fatal("not recorded")
	}
	_, answer, wait = startCLI(t, "lint", "--wiki", dir)
	answer("What next?", down+"\r") // list
	answer("known uncited claim", "")
	wait()

	useAgent(t, "echo all consistent")
	screen, answer, wait = startCLI(t, "lint", "--wiki", dir)
	answer("What next?", down+"\r") // health check
	wait()
	if !strings.Contains(screen(), "all consistent") {
		t.Errorf("no report:\n%s", screen())
	}
}

// An agent can have a terminal; it gets none of the offers.
func TestAgentAtATerminalIsOfferedNothing(t *testing.T) {
	env(t)
	dir := ledgerWiki(t)
	useAgent(t, "cat <<'EOF'\n"+ledgerAnswer+"\nEOF")
	mustRun(t, "query", "How often?", "--wiki", dir)
	id := strings.TrimSuffix(filepath.Base(answers(t, dir)[0]), ".md")
	up := upstream(t, "other", map[string]string{"b.md": "b\n"})
	t.Setenv("CLAUDECODE", "1")

	fails := func(want string, args ...string) {
		t.Helper()
		_, answer, _ := startCLI(t, append(args, "--wiki", dir)...)
		answer(want, "")
	}
	fails("not removed", "sources", "remove", "sum-RFC")
	lock := filepath.Join(dir, ".loremd", "lock")
	write(t, lock, "holder = \"bob\"\n")
	fails("rerun with --force", "pull", "--due")
	if err := os.Remove(lock); err != nil {
		t.Fatal(err)
	}

	// These run to the end without a keystroke, except add's confirm, as before.
	for _, args := range [][]string{{"lint"}, {"file", id}} {
		screen, answer, wait := startCLI(t, append(args, "--wiki", dir)...)
		if args[0] == "file" {
			answer("Page title", "\r") // asked before this change
		}
		wait()
		if s := screen(); strings.Contains(s, "What next?") || strings.Contains(s, "Page kind") {
			t.Errorf("%v offered:\n%s", args, s)
		}
	}
	screen, answer, wait := startCLI(t, "add", "git", remote(up), "--wiki", dir, "--once", "--proposed=false")
	answer("Add it as", "n")
	wait()
	if strings.Contains(screen(), "Page title") {
		t.Errorf("add offered the name:\n%s", screen())
	}
}
