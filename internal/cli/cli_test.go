package cli_test

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/linaking/loremd/v2/internal/cli"
	"github.com/linaking/loremd/v2/internal/wiki"
)

// env isolates a test from the real user config and git identity.
func env(t *testing.T) {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("LOREMD_WIKI", "")
	t.Setenv("LOREMD_AGENT", "")
	t.Setenv("CLAUDECODE", "") // set when an agent runs these tests
	t.Setenv("GIT_AUTHOR_NAME", "Ada Lovelace")
	t.Setenv("GIT_AUTHOR_EMAIL", "ada@example.com")
	t.Setenv("GIT_COMMITTER_NAME", "Ada Lovelace")
	t.Setenv("GIT_COMMITTER_EMAIL", "ada@example.com")
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	// remote's URLs lead to repos on disk.
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "url.file://.insteadOf")
	t.Setenv("GIT_CONFIG_VALUE_0", "https://git.test")
	t.Chdir(t.TempDir())
}

func run(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	root := cli.NewRoot()
	root.SetArgs(args)
	root.SetOut(&out)
	root.SetErr(&out)
	err := root.Execute()
	return out.String(), err
}

func mustRun(t *testing.T, args ...string) string {
	t.Helper()
	out, err := run(t, args...)
	if err != nil {
		t.Fatalf("loremd %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return out
}

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(out)
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// newWiki inits a wiki in a fresh directory outside the cwd and returns its path.
func newWiki(t *testing.T, name string, extra ...string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), name)
	mustRun(t, append([]string{"init", dir, "--name", name}, extra...)...)
	return dir
}

func TestInitCreatesWikiAndFirstCommit(t *testing.T) {
	env(t)
	dir := newWiki(t, "payments")

	toml := read(t, filepath.Join(dir, "loremd.toml"))
	for _, want := range []string{"id = ", `"entity"`, `"concept"`, `"comparison"`, `"overview"`, `"synthesis"`, `"summary"`, "batch_bytes = 150000", "split_bytes = 500000"} {
		if !strings.Contains(toml, want) {
			t.Errorf("loremd.toml missing %q:\n%s", want, toml)
		}
	}
	for _, f := range []string{"schema.md", "index.md", "log.md", ".gitignore"} {
		if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
			t.Errorf("missing %s: %v", f, err)
		}
	}
	if got := git(t, dir, "rev-list", "--count", "HEAD"); strings.TrimSpace(got) != "1" {
		t.Errorf("want 1 commit, got %s", got)
	}
	if st := git(t, dir, "status", "--porcelain"); st != "" {
		t.Errorf("working tree not clean after init:\n%s", st)
	}
	if !strings.Contains(read(t, filepath.Join(dir, "log.md")), "] init | payments") {
		t.Errorf("log.md has no init entry:\n%s", read(t, filepath.Join(dir, "log.md")))
	}
}

func TestPageKindsNeedAUsableAbbreviation(t *testing.T) {
	env(t)
	dir := newWiki(t, "w")
	config := filepath.Join(dir, "loremd.toml")
	good := read(t, config)
	const ent = "abbreviation = \"ent\"\n"
	for _, tc := range []struct{ old, new, want string }{
		{ent, "", `page kind "entity" has no abbreviation`},
		{ent, "abbreviation = \"e/t\"\n", `can't have the abbreviation "e/t"`},
		{ent, "abbreviation = \"e-t\"\n", `can't have the abbreviation "e-t"`},
		{ent, "abbreviation = \" \"\n", `can't have the abbreviation " "`},
		{ent, "abbreviation = \"ent \"\n", `can't have the abbreviation "ent "`},
		{`name = "summary"`, `name = "source"`, `no page kind "summary"`},
	} {
		if !strings.Contains(good, tc.old) {
			t.Fatalf("no %q in:\n%s", tc.old, good)
		}
		write(t, config, strings.Replace(good, tc.old, tc.new, 1))
		if out, err := run(t, "schema", "--wiki", dir); err == nil || !strings.Contains(out, tc.want) {
			t.Errorf("%q: want %q, got %v:\n%s", tc.new, tc.want, err, out)
		}
	}
}

func TestInitRefusesExistingWiki(t *testing.T) {
	env(t)
	dir := newWiki(t, "payments")
	if _, err := run(t, "init", dir, "--name", "again"); err == nil {
		t.Fatal("second init succeeded")
	}
}

func TestInitGeneratesDistinctIDs(t *testing.T) {
	env(t)
	a := read(t, filepath.Join(newWiki(t, "a"), "loremd.toml"))
	b := read(t, filepath.Join(newWiki(t, "b"), "loremd.toml"))
	if strings.SplitN(a, "\n", 2)[0] == strings.SplitN(b, "\n", 2)[0] {
		t.Fatalf("ids match: %q", strings.SplitN(a, "\n", 2)[0])
	}
}

// schemaOf reports which wiki `loremd schema` resolved to, by a marker in its schema.md.
func schemaOf(t *testing.T, args ...string) string {
	t.Helper()
	out := mustRun(t, append([]string{"schema"}, args...)...)
	for _, line := range strings.Split(out, "\n") {
		if m, ok := strings.CutPrefix(line, "marker: "); ok {
			return m
		}
	}
	t.Fatalf("no marker in schema output:\n%s", out)
	return ""
}

func markedWiki(t *testing.T, name string, extra ...string) string {
	t.Helper()
	dir := newWiki(t, name, extra...)
	write(t, filepath.Join(dir, "schema.md"), "# Schema\n\nmarker: "+name+"\n")
	return dir
}

func TestSchemaPrintsKindsAndRules(t *testing.T) {
	env(t)
	dir := markedWiki(t, "payments")
	out := mustRun(t, "schema", "--wiki", dir)
	for _, want := range []string{"- entity (ent): ", "- summary (sum): Built in.", "marker: payments"} {
		if !strings.Contains(out, want) {
			t.Errorf("schema output missing %q:\n%s", want, out)
		}
	}
}

func TestWikiResolutionOrder(t *testing.T) {
	env(t)
	flagW := markedWiki(t, "flag")
	envW := markedWiki(t, "env")
	cwdW := markedWiki(t, "cwd")
	markedWiki(t, "dflt", "--default")

	if got := schemaOf(t); got != "dflt" {
		t.Errorf("outside any wiki: got %s, want the default wiki", got)
	}
	t.Chdir(filepath.Join(cwdW))
	if err := os.MkdirAll("deep/er", 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir("deep/er")
	if got := schemaOf(t); got != "cwd" {
		t.Errorf("inside a wiki: got %s, want the containing wiki", got)
	}
	t.Setenv("LOREMD_WIKI", envW)
	if got := schemaOf(t); got != "env" {
		t.Errorf("LOREMD_WIKI set: got %s", got)
	}
	if got := schemaOf(t, "--wiki", flagW); got != "flag" {
		t.Errorf("--wiki path: got %s", got)
	}
	if got := schemaOf(t, "--wiki", "cwd"); got != "cwd" {
		t.Errorf("--wiki name: got %s", got)
	}
	t.Setenv("LOREMD_WIKI", "flag")
	if got := schemaOf(t); got != "flag" {
		t.Errorf("LOREMD_WIKI by name: got %s", got)
	}
}

func TestNoWikiFound(t *testing.T) {
	env(t)
	if out, err := run(t, "schema"); err == nil || !strings.Contains(out, "no wiki") {
		t.Fatalf("want a no-wiki error, got %v:\n%s", err, out)
	}
	if _, err := run(t, "schema", "--wiki", "nope"); err == nil {
		t.Fatal("unknown --wiki succeeded")
	}
}

func TestWikiCommands(t *testing.T) {
	env(t)
	dir := newWiki(t, "payments")

	mustRun(t, "wiki", "add", "pay2", dir)
	if _, err := run(t, "wiki", "add", "pay2", dir); err == nil {
		t.Error("adding a taken name succeeded")
	}
	if _, err := run(t, "wiki", "add", "bogus", t.TempDir()); err == nil {
		t.Error("adding a non-wiki succeeded")
	}
	mustRun(t, "wiki", "default", "pay2")
	out := mustRun(t, "wiki", "list")
	if !strings.Contains(out, "payments") || !strings.Contains(out, "pay2") || !strings.Contains(out, dir) {
		t.Errorf("list missing wikis:\n%s", out)
	}
	if !strings.Contains(out, "* pay2") {
		t.Errorf("list doesn't mark the default:\n%s", out)
	}
	if _, err := run(t, "wiki", "default", "nope"); err == nil {
		t.Error("defaulting to an unknown name succeeded")
	}

	mustRun(t, "wiki", "remove", "pay2")
	out = mustRun(t, "wiki", "list")
	if strings.Contains(out, "pay2") {
		t.Errorf("removed wiki still listed:\n%s", out)
	}
	if _, err := run(t, "schema"); err == nil {
		t.Error("removing the default wiki left it as the default")
	}
	if _, err := run(t, "wiki", "remove", "pay2"); err == nil {
		t.Error("removing an unknown name succeeded")
	}
}

func TestWikiCommandsNeedArgsWithoutTerminal(t *testing.T) {
	env(t)
	for _, args := range [][]string{{"init"}, {"wiki", "add"}, {"wiki", "remove"}, {"wiki", "default"}} {
		if out, err := run(t, args...); err == nil || !strings.Contains(out, "missing") {
			t.Errorf("loremd %v: want a missing-argument error, got %v:\n%s", args, err, out)
		}
	}
}

func commitCount(t *testing.T, dir string) string {
	return strings.TrimSpace(git(t, dir, "rev-list", "--count", "HEAD"))
}

func TestCommitHandEditsFromOutsideTheWiki(t *testing.T) {
	env(t)
	dir := newWiki(t, "payments")
	write(t, filepath.Join(dir, "pages", "ent-Ledger.md"), "---\nkind: entity\ndescription: The double-entry store.\n---\n\n- [idempotency](con-idempotency.md)\n- [Loose](Loose.md)\n")
	write(t, filepath.Join(dir, "pages", "con-idempotency.md"), "---\nkind: concept\ndescription: Retries are safe.\nparent: ent-Ledger\n---\n")
	write(t, filepath.Join(dir, "pages", "Loose.md"), "No frontmatter, just [Ledger](ent-Ledger.md).[^1]\n\n[^1]: Stated by Ada Lovelace <ada@example.com>, 2026-12-18\n")
	write(t, filepath.Join(dir, "raw", "sum-rfc", "notes.md"), "---\nkind: entity\n---\nraw is not a page\n")
	git(t, dir, "add", "raw")
	git(t, dir, "commit", "-qm", "as a pull would")

	mustRun(t, "commit", "--wiki", "payments")

	wantIndex := `# Index

## entity

- [Ledger](pages/ent-Ledger.md): The double-entry store.

## concept

- [idempotency](pages/con-idempotency.md): Retries are safe.

## (no page kind)

- [Loose](pages/Loose.md)
`
	if got := read(t, filepath.Join(dir, "index.md")); got != wantIndex {
		t.Errorf("index.md:\n%s\nwant:\n%s", got, wantIndex)
	}
	log := read(t, filepath.Join(dir, "log.md"))
	for _, want := range []string{"] edit | hand edits\n", "- created [Ledger](pages/ent-Ledger.md)\n", "- created [idempotency](pages/con-idempotency.md)\n", "- created [Loose](pages/Loose.md)\n"} {
		if !strings.Contains(log, want) {
			t.Errorf("log.md missing %q:\n%s", want, log)
		}
	}
	if strings.Contains(log, "notes") {
		t.Errorf("log.md lists a raw file as a page:\n%s", log)
	}
	if commitCount(t, dir) != "3" || git(t, dir, "status", "--porcelain") != "" {
		t.Errorf("want 3 commits and a clean tree, got %s commits:\n%s", commitCount(t, dir), git(t, dir, "status", "--porcelain"))
	}
	if _, err := os.Stat(filepath.Join(dir, ".loremd", "lock")); !os.IsNotExist(err) {
		t.Errorf("lock not released: %v", err)
	}

	// Unchanged wiki: the index rebuilds byte-identical, so there's nothing to commit.
	out := mustRun(t, "commit", "--wiki", "payments")
	if !strings.Contains(out, "Nothing to commit") || commitCount(t, dir) != "3" {
		t.Errorf("unchanged wiki committed (%s commits):\n%s", commitCount(t, dir), out)
	}

	write(t, filepath.Join(dir, "pages", "ent-Ledger.md"), "---\nkind: entity\ndescription: Changed.\n---\n")
	if err := os.Remove(filepath.Join(dir, "pages", "Loose.md")); err != nil {
		t.Fatal(err)
	}
	mustRun(t, "commit", "--wiki", dir)
	log = read(t, filepath.Join(dir, "log.md"))
	if !strings.Contains(log, "- deleted [Loose](pages/Loose.md)\n") || !strings.Contains(log, "- updated [Ledger](pages/ent-Ledger.md)\n") {
		t.Errorf("log.md missing update/delete:\n%s", log)
	}
}

func TestCommitFailsFastOnAnotherHoldersLock(t *testing.T) {
	env(t)
	dir := newWiki(t, "payments")
	write(t, filepath.Join(dir, ".loremd", "lock"), "holder = \"grace@laptop\"\noperation = \"ingest\"\n")
	write(t, filepath.Join(dir, "pages", "Page.md"), "[Other](Other.md)\n")
	write(t, filepath.Join(dir, "pages", "Other.md"), "[Page](Page.md)\n")

	out, err := run(t, "commit", "--wiki", dir)
	if err == nil || !strings.Contains(out, "grace@laptop") {
		t.Fatalf("want a lock error naming the holder, got %v:\n%s", err, out)
	}
	if commitCount(t, dir) != "1" {
		t.Fatal("committed despite the lock")
	}
	if !strings.Contains(read(t, filepath.Join(dir, ".loremd", "lock")), "grace@laptop") {
		t.Fatal("another holder's lock was touched without --force")
	}

	out = mustRun(t, "commit", "--wiki", dir, "--force")
	if !strings.Contains(out, "grace@laptop") || commitCount(t, dir) != "2" {
		t.Fatalf("--force didn't report the old holder and commit:\n%s", out)
	}
}

func TestCommitAcceptsFrontmatterEdgeCases(t *testing.T) {
	env(t)
	dir := newWiki(t, "payments")
	write(t, filepath.Join(dir, "pages", "con-NoNewline.md"), "---\nkind: concept\ndescription: Ends at the fence.\nparent: Empty\n---")
	write(t, filepath.Join(dir, "pages", "Empty.md"), "---\n---\n[NoNewline](con-NoNewline.md)\n")
	write(t, filepath.Join(dir, "notes", ".drafts", "Hidden.md"), "draft\n")

	mustRun(t, "commit", "--wiki", dir)
	index := read(t, filepath.Join(dir, "index.md"))
	if !strings.Contains(index, "- [NoNewline](pages/con-NoNewline.md): Ends at the fence.") || !strings.Contains(index, "- [Empty](pages/Empty.md)") {
		t.Errorf("index.md:\n%s", index)
	}
	if log := read(t, filepath.Join(dir, "log.md")); strings.Contains(log, "Hidden") {
		t.Errorf("log.md lists a page in a dot-folder the index skips:\n%s", log)
	}
}

// project is a git repo with a commit, plus a staged and an unstaged change.
func project(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	git(t, dir, "init", "-q")
	write(t, filepath.Join(dir, "code.go"), "one\n")
	write(t, filepath.Join(dir, ".gitignore"), "local/\n")
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-qm", "start")
	write(t, filepath.Join(dir, "code.go"), "two\n")
	git(t, dir, "add", "code.go")
	write(t, filepath.Join(dir, "code.go"), "three\n")
	write(t, filepath.Join(dir, "notes.txt"), "untracked\n")
	return dir
}

// linkedPages writes two pages that pass lint, con-name and con-Top, each the other's parent.
func linkedPages(t *testing.T, dir, name string) {
	t.Helper()
	for page, parent := range map[string]string{name: "Top", "Top": name} {
		write(t, filepath.Join(dir, "pages", "con-"+page+".md"), "---\nkind: concept\ndescription: d\nparent: con-"+parent+"\n---\n# "+page+"\n")
	}
}

// outside is how everything but the wiki folder stands.
func outside(t *testing.T, repo string) string {
	t.Helper()
	return git(t, repo, "status", "--porcelain", "--", ".", ":(exclude)wiki") + git(t, repo, "diff", "--cached", "--", "code.go") + read(t, filepath.Join(repo, "code.go"))
}

func TestNestedWikiLeavesTheProjectAlone(t *testing.T) {
	env(t)
	repo := project(t)
	before := outside(t, repo)
	dir := filepath.Join(repo, "wiki")
	mustRun(t, "init", dir, "--name", "x")
	if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
		t.Fatal("nested wiki has its own .git")
	}

	linkedPages(t, dir, "Old")
	if out := mustRun(t, "commit", "--wiki", dir); !strings.Contains(out, "Old") {
		t.Errorf("commit didn't name the page:\n%s", out)
	}
	mustRun(t, "rename", "con-Old", "New", "--wiki", dir)

	// A file becomes a folder. The hook must see git's usual pathspecs.
	asset := filepath.Join(dir, "assets")
	write(t, asset, "file\n")
	mustRun(t, "commit", "--wiki", dir)
	if err := os.Remove(asset); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(asset, "y.txt"), "folder\n")
	linkedPages(t, dir, "Other")
	mustRun(t, "commit", "--wiki", dir)
	if s := git(t, repo, "status", "--porcelain", "--", "wiki"); s != "" {
		t.Errorf("wiki left changed:\n%s", s)
	}

	// A failing hook rolls the rename back.
	hook := filepath.Join(repo, ".git", "hooks", "pre-commit")
	write(t, hook, "#!/bin/sh\nexit 1\n")
	if err := os.Chmod(hook, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := run(t, "rename", "con-New", "Newer", "--wiki", dir); err == nil {
		t.Fatal("the project's hook didn't run")
	}
	if s := git(t, repo, "status", "--porcelain", "--", "wiki"); s != "" {
		t.Errorf("wiki left changed:\n%s", s)
	}
	if _, err := run(t, "init", filepath.Join(repo, "second"), "--name", "y"); err == nil {
		t.Fatal("init passed a failing hook")
	}
	if err := os.Remove(hook); err != nil {
		t.Fatal(err)
	}

	if got := outside(t, repo); got != before {
		t.Errorf("outside changed:\n%s\nwant:\n%s", got, before)
	}
	if files := git(t, repo, "log", "--format=", "--name-only", "HEAD~5..HEAD"); strings.Contains(files, "code.go") || strings.Contains(files, "notes.txt") {
		t.Errorf("committed outside the wiki:\n%s", files)
	}
}

func TestNestedWikiRefusesToCommitDuringAMerge(t *testing.T) {
	env(t)
	repo := t.TempDir()
	git(t, repo, "init", "-q")
	dir := filepath.Join(repo, "wiki")
	mustRun(t, "init", dir, "--name", "x")
	git(t, repo, "checkout", "-qb", "other")
	git(t, repo, "commit", "-qm", "other", "--allow-empty")
	git(t, repo, "checkout", "-q", "-")
	git(t, repo, "merge", "-q", "--no-ff", "--no-commit", "other")
	linkedPages(t, dir, "A")
	if _, err := run(t, "commit", "--wiki", dir); err == nil || !strings.Contains(err.Error(), "merge is in progress") {
		t.Fatalf("commit during a merge: %v", err)
	}
	read(t, filepath.Join(dir, "pages", "con-A.md"))
}

func TestInitInAnIgnoredFolderMakesItsOwnRepo(t *testing.T) {
	env(t)
	repo := project(t)
	dir := filepath.Join(repo, "local", "wiki")
	if out := mustRun(t, "init", dir, "--name", "x"); !strings.Contains(out, "ignores that folder") {
		t.Errorf("init didn't say the folder is ignored:\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(dir, ".git")); err != nil {
		t.Fatal(err)
	}
}

func TestInitRefusesAnExistingGitRepo(t *testing.T) {
	env(t)
	dir := t.TempDir()
	git(t, dir, "init", "-q")
	if _, err := run(t, "init", dir, "--name", "x"); err == nil {
		t.Fatal("init inside an existing git repo succeeded")
	}
}

func TestInitNeverOverwritesExistingFiles(t *testing.T) {
	env(t)
	dir := t.TempDir()
	write(t, filepath.Join(dir, "schema.md"), "mine\n")
	if _, err := run(t, "init", dir, "--name", "x"); err == nil {
		t.Fatal("init over an existing schema.md succeeded")
	}
	if read(t, filepath.Join(dir, "schema.md")) != "mine\n" {
		t.Fatal("init changed an existing schema.md")
	}
}

func TestFailedInitCanBeRetried(t *testing.T) {
	env(t)
	dir := filepath.Join(t.TempDir(), "w")
	// Make git refuse to guess an identity, so the first commit fails.
	t.Setenv("GIT_AUTHOR_NAME", "")
	t.Setenv("GIT_AUTHOR_EMAIL", "")
	t.Setenv("GIT_COMMITTER_NAME", "")
	t.Setenv("GIT_COMMITTER_EMAIL", "")
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "user.useConfigOnly")
	t.Setenv("GIT_CONFIG_VALUE_0", "true")
	if _, err := run(t, "init", dir, "--name", "w"); err == nil {
		t.Fatal("init without a git identity succeeded")
	}
	env(t)
	mustRun(t, "init", dir, "--name", "w")
}

func TestCommitRefusesWhenLintFailsAndLeavesEdits(t *testing.T) {
	env(t)
	dir := newWiki(t, "payments")
	page := "---\nkind: entity\n---\n\nAn uncited claim.\n"
	write(t, filepath.Join(dir, "pages", "ent-Ledger.md"), page)
	index := read(t, filepath.Join(dir, "index.md"))

	out, err := run(t, "commit", "--wiki", dir)
	if err == nil || !strings.Contains(out, "pages/ent-Ledger.md:5: claim has no footnote") || !strings.Contains(out, "nothing committed") {
		t.Fatalf("want lint problems and a refusal, got %v:\n%s", err, out)
	}
	if commitCount(t, dir) != "1" || read(t, filepath.Join(dir, "pages", "ent-Ledger.md")) != page || read(t, filepath.Join(dir, "index.md")) != index {
		t.Error("a failed lint committed or touched the wiki")
	}
	if _, err := os.Stat(filepath.Join(dir, ".loremd", "lock")); !os.IsNotExist(err) {
		t.Errorf("lock not released: %v", err)
	}
	if out, err := run(t, "lint", "--wiki", dir); err == nil || !strings.Contains(out, "claim has no footnote") {
		t.Errorf("lint: want the same problem and an error, got %v:\n%s", err, out)
	}
}

func TestKnownUncitedClaimsLetCommitThrough(t *testing.T) {
	env(t)
	dir := newWiki(t, "payments")
	ledger := filepath.Join(dir, "pages", "ovr-Ledger.md")
	write(t, filepath.Join(dir, "pages", "con-Entry.md"), "---\nkind: concept\nparent: ovr-Ledger\n---\n")
	write(t, ledger, "---\nkind: overview\n---\n\nOld claim one.\n\nOld claim two.\n\n[Ledger](ovr-Ledger.md)\n")
	if _, err := run(t, "commit", "--wiki", dir); err == nil {
		t.Fatal("committed uncited claims")
	}
	out := mustRun(t, "lint", "--wiki", dir, "--record-uncited")
	if !strings.Contains(out, "Recorded 2 uncited claim(s)") || commitCount(t, dir) != "2" {
		t.Fatalf("want the claims recorded and committed, got %s commits:\n%s", commitCount(t, dir), out)
	}
	file := filepath.Join(dir, "uncited.txt")
	recorded := read(t, file)
	if out, err := run(t, "lint", "--wiki", dir, "--record-uncited"); err == nil || read(t, file) != recorded || commitCount(t, dir) != "2" {
		t.Fatalf("a second --record-uncited succeeded or changed the file:\n%s", out)
	}
	out = mustRun(t, "lint", "--wiki", dir)
	if !strings.Contains(out, "2 known uncited claim(s) remain") {
		t.Errorf("lint doesn't say how many remain:\n%s", out)
	}
	if out := mustRun(t, "lint", "--wiki", dir, "--uncited"); !strings.Contains(out, "ovr-Ledger.md:5: known uncited claim") {
		t.Errorf("--uncited doesn't list them:\n%s", out)
	}

	// A new uncited claim fails commit; citing one recorded claim drops its entry.
	write(t, ledger, "---\nkind: overview\n---\n\nOld claim one.\n\nOld claim two.[^1]\n\nNew claim.\n\n[Ledger](ovr-Ledger.md)\n\n[^1]: Stated by Ada Lovelace <ada@example.com>, 2026-12-18\n")
	if out, err := run(t, "commit", "--wiki", dir); err == nil || !strings.Contains(out, "ovr-Ledger.md:9: claim has no footnote") {
		t.Fatalf("want the new claim refused, got %v:\n%s", err, out)
	}
	write(t, ledger, "---\nkind: overview\n---\n\nOld claim one.\n\nOld claim two.[^1]\n\n[Ledger](ovr-Ledger.md)\n\n[^1]: Stated by Ada Lovelace <ada@example.com>, 2026-12-18\n")
	mustRun(t, "commit", "--wiki", dir)
	if got := strings.Count(read(t, file), " ovr-Ledger\n"); got != 1 || git(t, dir, "status", "--porcelain") != "" {
		t.Errorf("want 1 entry left and a clean tree, got %d:\n%s", got, read(t, file))
	}

	// Editing the last recorded claim fails commit; deleting it removes the file.
	write(t, ledger, "---\nkind: overview\n---\n\nOld claim one, edited.\n\n[Ledger](ovr-Ledger.md)\n")
	if out, err := run(t, "commit", "--wiki", dir); err == nil || !strings.Contains(out, "ovr-Ledger.md:5: claim has no footnote") {
		t.Fatalf("want the edited claim refused, got %v:\n%s", err, out)
	}
	write(t, ledger, "---\nkind: overview\n---\n\n[Ledger](ovr-Ledger.md)\n")
	mustRun(t, "commit", "--wiki", dir)
	if _, err := os.Stat(file); !os.IsNotExist(err) || git(t, dir, "status", "--porcelain") != "" {
		t.Errorf("want uncited.txt gone and a clean tree: %v\n%s", err, git(t, dir, "status", "--porcelain"))
	}
}

func TestAPageOutsidePagesIsReported(t *testing.T) {
	env(t)
	dir := newWiki(t, "payments")
	write(t, filepath.Join(dir, "pages", "sum-RFC 12.md"), "---\nkind: summary\n---\n")
	write(t, filepath.Join(dir, "pages", "ent-Payments.md"), "---\nkind: entity\n---\n\nPayments use the [ledger](ent-ledger.md).[^1]\n\n[^1]: Source: [RFC 12](<sum-RFC 12.md>)\n")
	write(t, filepath.Join(dir, "pages", "ent-Ledger.md"), "---\nkind: entity\nparent: ent-Payments\n---\n")
	mustRun(t, "commit", "--wiki", dir)

	if err := os.Rename(filepath.Join(dir, "pages", "ent-Ledger.md"), filepath.Join(dir, "ent-Ledger.md")); err != nil {
		t.Fatal(err)
	}
	if out, err := run(t, "lint", "--wiki", dir); err == nil || !strings.Contains(out, "ent-Ledger.md:1: a page must be a file directly in pages/") {
		t.Errorf("lint after a move: %v\n%s", err, out)
	}
}

func todoWiki(t *testing.T) string {
	t.Helper()
	dir := newWiki(t, "payments")
	write(t, filepath.Join(dir, "pages", "ent-Ledger.md"), "---\nkind: entity\n---\n\n- [Payments](ent-Payments.md)\n\n- [ ] Pull the docs for settlement\n- [x] Already done\n\n```\n- [ ] in a code block\n```\n")
	write(t, filepath.Join(dir, "pages", "ent-Payments.md"), "---\nkind: entity\n---\n\n- [Ledger](ent-Ledger.md)\n\n## Conflicts\n\n- [ ] Conflict: [Ledger](ent-Ledger.md) says X; [Payments](ent-Payments.md) says Y\n")
	mustRun(t, "commit", "--wiki", dir)
	return dir
}

func TestTodoListsOpenTodosFromOutsideTheWiki(t *testing.T) {
	env(t)
	dir := todoWiki(t)
	want := "pages/ent-Ledger.md:7: Pull the docs for settlement\npages/ent-Payments.md:9: Conflict: [Ledger](ent-Ledger.md) says X; [Payments](ent-Payments.md) says Y\n"
	if out := mustRun(t, "todo", "--wiki", dir); out != want {
		t.Errorf("todo:\n%s\nwant:\n%s", out, want)
	}
}

func TestTodoDoneMarksAndCommits(t *testing.T) {
	env(t)
	dir := todoWiki(t)

	mustRun(t, "todo", "done", "pages/ent-Ledger.md:7", "--wiki", dir)
	if page := read(t, filepath.Join(dir, "pages", "ent-Ledger.md")); !strings.Contains(page, "\n- [x] Pull the docs for settlement\n") {
		t.Errorf("not marked done:\n%s", page)
	}
	if log := read(t, filepath.Join(dir, "log.md")); !strings.Contains(log, "] todo | done: Pull the docs for settlement\n\n- updated [Ledger](pages/ent-Ledger.md)\n") {
		t.Errorf("log.md:\n%s", log)
	}
	if commitCount(t, dir) != "3" || git(t, dir, "status", "--porcelain") != "" {
		t.Errorf("want 3 commits and a clean tree, got %s:\n%s", commitCount(t, dir), git(t, dir, "status", "--porcelain"))
	}

	// By page name, ignoring case.
	mustRun(t, "todo", "done", "ent-payments:9", "--wiki", dir)
	if out := mustRun(t, "todo", "--wiki", dir); out != "No open todos.\n" {
		t.Errorf("todo after marking both done:\n%s", out)
	}

	for _, arg := range []string{"pages/ent-Ledger.md:7", "pages/ent-Ledger.md:11", "ent-Ledger", "ent-Ledger:x"} {
		if out, err := run(t, "todo", "done", arg, "--wiki", dir); err == nil {
			t.Errorf("todo done %s: want an error, got:\n%s", arg, out)
		}
	}
	if out, err := run(t, "todo", "done", "--wiki", dir); err == nil || !strings.Contains(out, "missing the todo") {
		t.Errorf("todo done without a todo: want a missing error, got %v:\n%s", err, out)
	}
	if commitCount(t, dir) != "4" {
		t.Errorf("a refused todo done committed: %s commits", commitCount(t, dir))
	}
}

func TestDoneChangesNothingIfOneTodoIsntOpen(t *testing.T) {
	env(t)
	dir := todoWiki(t)
	w, err := wiki.Resolve(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Done(wiki.Todo{Path: "ent-Ledger", Line: 7}, wiki.Todo{Path: "ent-Ledger", Line: 8}); err == nil {
		t.Error("want an error for the todo that's already done")
	}
	if s := git(t, dir, "status", "--porcelain"); s != "" {
		t.Errorf("changed:\n%s", s)
	}
}

func TestAddClonesOnceAndRemovesTheClone(t *testing.T) {
	env(t)
	repo := t.TempDir()
	git(t, repo, "init", "-q")
	os.WriteFile(filepath.Join(repo, "a.md"), []byte("a\n"), 0o644)
	git(t, repo, "add", "a.md")
	git(t, repo, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "-m", "a")
	t.Chdir(newWiki(t, "w"))
	// A remote URL needs no approval, so add goes on to pull; git reads it from repo.
	const url = "https://example.invalid/r"
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "url.file://"+repo+".insteadOf")
	t.Setenv("GIT_CONFIG_VALUE_0", url)
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	clones := func() []string {
		m, _ := filepath.Glob(filepath.Join(tmp, "loremd-git-*"))
		return m
	}
	if out, err := run(t, "add", "git", url, "--once"); err == nil {
		t.Fatalf("added without --yes: %s", out)
	}
	if left := clones(); left != nil {
		t.Errorf("declined add left %q", left)
	}
	trace := filepath.Join(t.TempDir(), "trace")
	t.Setenv("GIT_TRACE", trace)
	if out := mustRun(t, "add", "git", url, "--once", "--yes"); !strings.Contains(out, "and pulled it") {
		t.Fatalf("not pulled: %s", out)
	}
	if log, err := os.ReadFile(trace); err != nil || strings.Count(string(log), "built-in: git clone ") != 1 {
		t.Errorf("want one clone (%v):\n%s", err, log)
	}
	if left := clones(); left != nil {
		t.Errorf("add left %q", left)
	}
}

// A quoted ~ reaches loremd unexpanded and must mean the home directory, not a folder named ~.
func TestInitAndWikiAddExpandTilde(t *testing.T) {
	env(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	for _, args := range [][]string{
		{"init", "~/w", "--name", "one"},
		{"wiki", "add", "two", "~/w"},
		{"schema", "--wiki", "~/w"},
	} {
		mustRun(t, args...)
	}
	if _, err := os.Stat(filepath.Join(home, "w", "loremd.toml")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat("~"); err == nil {
		t.Fatal("made a folder named ~")
	}
}
