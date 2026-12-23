package cli_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// useAgent configures a shell script as the agent command. The script finds its
// instructions in $doc, a file, and the wiki in $LOREMD_WIKI. It returns $doc's path.
func useAgent(t *testing.T, script string) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", dir)
	doc := filepath.Join(dir, "doc")
	path := filepath.Join(dir, "agent.sh")
	write(t, path, "doc='"+doc+"'\ncat > \"$doc\"\n"+script+"\n")
	config := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "loremd", "config.toml")
	old, _ := os.ReadFile(config)
	before, _, _ := strings.Cut(string(old), "[agent]")
	write(t, config, before+"[agent]\ncommand = \"sh '"+path+"'\"\n")
	return doc
}

const ledgerPage = "---\nkind: entity\ndescription: The ledger.\nparent: \"[[sum-RFC|RFC]]\"\n---\n\nLedgers post.[^1]\n\n[^1]: [[sum-RFC|RFC]], raw/sum-rfc/a.md:1\n"

const ledgerAnswer = "They post daily.[^1]\n\n[^1]: [[sum-RFC|RFC]], raw/sum-rfc/a.md:1\n\n## Pages\n\n- [[ent-Ledger|Ledger]]"

// ledgerWiki is a wiki with one ingested source, RFC, and a page that cites it.
func ledgerWiki(t *testing.T) string {
	t.Helper()
	dir := newWiki(t, "w")
	addSource(t, dir, "RFC", map[string]string{"a.md": "one\n"})
	mustRun(t, "ingest", "--print", "--wiki", dir)
	write(t, filepath.Join(dir, "entity", "ent-Ledger.md"), ledgerPage)
	mustRun(t, "commit", "--wiki", dir)
	return dir
}

func answers(t *testing.T, dir string) []string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, ".loremd", "answers", "*.md"))
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func TestIngestRunMode(t *testing.T) {
	env(t)
	dir := newWiki(t, "w")
	limits(t, dir, 5, 100)
	addSource(t, dir, "RFC", map[string]string{"a.md": "one\n", "b.md": "two\n"})
	lock, page := filepath.Join(dir, ".loremd", "lock"), filepath.Join(dir, "entity", "ent-Ledger.md")
	printed := mustRun(t, "ingest", "--print", "--wiki", dir)
	mustRun(t, "commit", "--abort", "--wiki", dir)
	before := commitCount(t, dir)
	pending := func() bool { return strings.Contains(read(t, summary(dir, "RFC")), "ingested: {}\n") }

	// A failing agent: nothing is committed, and the next ingest can just run.
	useAgent(t, "exit 3")
	out, err := run(t, "ingest", "--wiki", dir)
	if err == nil || !strings.Contains(out, "exit status 3") || exists(lock) || !pending() || commitCount(t, dir) != before {
		t.Fatalf("failed agent: %v\n%s", err, out)
	}

	// An agent that changed nothing must not get the batch recorded as ingested.
	useAgent(t, "echo done")
	out, err = run(t, "ingest", "--wiki", dir)
	if err == nil || !strings.Contains(out, "changed nothing") || !exists(lock) || !pending() || commitCount(t, dir) != before {
		t.Fatalf("idle agent: %v\n%s", err, out)
	}
	mustRun(t, "commit", "--abort", "--wiki", dir)

	// An agent that abandons the session.
	loremd := "LOREMD_TEST_AS_CLI=1 '" + os.Args[0] + "' "
	useAgent(t, loremd+"commit --abort")
	if out, err := run(t, "ingest", "--wiki", dir); err == nil || !strings.Contains(out, "abandoned the session") || !pending() {
		t.Fatalf("abandoning agent: %v\n%s", err, out)
	}

	// Lint runs before the commit, and a failure leaves the session open to fix.
	writePage := "mkdir -p \"$LOREMD_WIKI/entity\"; cat > \"$LOREMD_WIKI/entity/ent-Ledger.md\" <<'EOF'\n%sEOF"
	useAgent(t, fmt.Sprintf(writePage, strings.Replace(ledgerPage, "a.md:1", "a.md:9", 1)))
	if out, err := run(t, "ingest", "--wiki", dir); err == nil || !strings.Contains(out, "not 9") || !exists(lock) || !pending() {
		t.Fatalf("lint failure: %v\n%s", err, out)
	}
	mustRun(t, "commit", "--abort", "--wiki", dir)
	os.Remove(page)

	// The CLI commits what the agent wrote. The agent got what --print prints, and started outside the wiki.
	doc := useAgent(t, "pwd > \"$doc.pwd\"\n"+fmt.Sprintf(writePage, ledgerPage))
	out = mustRun(t, "ingest", "--wiki", dir)
	if read(t, doc) != printed {
		t.Errorf("the agent got another document than --print prints:\n%s", read(t, doc))
	}
	if strings.HasPrefix(read(t, doc+".pwd"), dir) {
		t.Error("the agent started in the wiki")
	}
	if exists(lock) || pending() || !strings.Contains(out, "created ent-Ledger") || !strings.Contains(out, "More raw sources are pending") {
		t.Errorf("not committed:\n%s", out)
	}
	clean(t, dir)

	// An agent that may run loremd commit closes the session itself.
	useAgent(t, "echo >> \"$LOREMD_WIKI/entity/ent-Ledger.md\"\n"+loremd+"commit")
	out = mustRun(t, "ingest", "--wiki", dir)
	if exists(lock) || !strings.Contains(out, "The agent committed") || strings.Contains(out, "More raw sources") {
		t.Errorf("agent's own commit:\n%s", out)
	}
	clean(t, dir)
	if out := mustRun(t, "ingest", "--wiki", dir); out != "Nothing is pending.\n" {
		t.Errorf("want nothing pending, got:\n%s", out)
	}
}

func TestQueryAndFile(t *testing.T) {
	env(t)
	dir := ledgerWiki(t)
	const question = "How often do ledgers post?"

	printed := mustRun(t, "query", question, "--wiki", dir)
	at := -1
	for _, want := range []string{"# Rules\n", "# Page kinds\n", "# Schema\n", "# Question\n", question, "# Instructions: query\n", "The wiki doesn't answer this."} {
		i := strings.Index(printed[at+1:], want)
		if i < 0 {
			t.Fatalf("missing, or out of order: %q in\n%s", want, printed)
		}
		at += 1 + i
	}
	if _, err := run(t, "query", "--wiki", dir); err == nil {
		t.Error("query without a question succeeded")
	}

	doc := useAgent(t, "printf '\\033'; cat <<'EOF'\n"+ledgerAnswer+"\nEOF")
	if out := mustRun(t, "query", question, "--print", "--wiki", dir); out != printed || exists(doc) {
		t.Errorf("--print ran the agent, or printed something else:\n%s", out)
	}
	out := mustRun(t, "query", question, "--wiki", dir)
	kept := answers(t, dir)
	if read(t, doc) != printed || !strings.Contains(out, ledgerAnswer) || strings.Contains(out, "\x1b") || len(kept) != 1 {
		t.Fatalf("kept %v; output:\n%q", kept, out)
	}
	clean(t, dir)
	id := strings.TrimSuffix(filepath.Base(kept[0]), ".md")
	if !strings.Contains(out, "loremd file "+id) {
		t.Errorf("query doesn't say how to file the answer:\n%s", out)
	}

	if out, err := run(t, "file", "--wiki", dir); err == nil || !strings.Contains(out, id+"  "+question) {
		t.Errorf("file without an answer should list them: %v\n%s", err, out)
	}
	for _, args := range [][]string{{"../../entity/ent-Ledger"}, {id, "--name", "ledger", "--kind", "entity"}, {id, "--name", "../x"}, {id, "--kind", "summary"}} {
		if out, err := run(t, append([]string{"file", "--wiki", dir}, args...)...); err == nil {
			t.Errorf("file %v succeeded:\n%s", args, out)
		}
	}
	clean(t, dir)

	mustRun(t, "file", id, "--wiki", dir)
	want := "---\nkind: synthesis\ndescription: How often do ledgers post?\nparent: '[[ent-Ledger|Ledger]]'\n---\n\n# How often do ledgers post\n\n" + ledgerAnswer + "\n"
	if got := read(t, filepath.Join(dir, "synthesis", "syn-How often do ledgers post.md")); strings.ReplaceAll(got, `"`, "'") != want {
		t.Errorf("filed page:\n%s\nwant:\n%s", got, want)
	}
	if log := read(t, filepath.Join(dir, "log.md")); !strings.Contains(log, "] file | syn-How often do ledgers post\n\n- created [[syn-How often do ledgers post|How often do ledgers post]]\n") {
		t.Errorf("log.md:\n%s", log)
	}
	clean(t, dir)

	// The name is taken now, and without a terminal nothing is written instead.
	before := commitCount(t, dir)
	if out, err := run(t, "file", id, "--wiki", dir); err == nil || !strings.Contains(out, `"syn-How often do ledgers post" is taken`) || !strings.Contains(out, "--name") || commitCount(t, dir) != before {
		t.Errorf("want a refusal asking for --name, got %v:\n%s", err, out)
	}
	clean(t, dir)
	// Another page kind's page can have the same title.
	mustRun(t, "file", id, "--name", "Ledger", "--wiki", dir)
	if got := read(t, filepath.Join(dir, "synthesis", "syn-Ledger.md")); !strings.Contains(got, "\n# Ledger\n") {
		t.Errorf("filed page:\n%s", got)
	}

	// An answer that says the wiki can't answer is kept, but not offered for filing.
	useAgent(t, "echo \"The wiki doesn't answer this.\"")
	if out := mustRun(t, "query", "Why?", "--wiki", dir); strings.Contains(out, "loremd file") {
		t.Errorf("offered to file a non-answer:\n%s", out)
	}
	newest := answers(t, dir)[1]
	if out, err := run(t, "file", strings.TrimSuffix(filepath.Base(newest), ".md"), "--wiki", dir); err == nil || !strings.Contains(out, "cites no page") {
		t.Errorf("filed a non-answer: %v\n%s", err, out)
	}

	for range 20 {
		mustRun(t, "query", "Why?", "--wiki", dir)
	}
	if left := answers(t, dir); len(left) != 20 || left[0] <= newest {
		t.Errorf("want the last 20 answers, got %d from %s", len(left), left[0])
	}

	useAgent(t, "echo please log in; exit 1")
	if out, err := run(t, "query", "Why?", "--wiki", dir); err == nil || !strings.Contains(out, "please log in") {
		t.Errorf("a failed agent's message is lost: %v\n%s", err, out)
	}
}

// Naming a wiki rewrites the user config, which must keep the agent command.
func TestAgentCommandSurvivesAConfigSave(t *testing.T) {
	env(t)
	useAgent(t, "true")
	newWiki(t, "w")
	if c := read(t, filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "loremd", "config.toml")); !strings.Contains(c, "[agent]\n") || !strings.Contains(c, "agent.sh") {
		t.Errorf("agent command lost:\n%s", c)
	}
}
