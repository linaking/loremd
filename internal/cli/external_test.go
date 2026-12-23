package cli_test

import (
	"bytes"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/linaking/loremd/internal/cli"
)

func runIn(t *testing.T, stdin string, args ...string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	root := cli.NewRoot()
	root.SetArgs(args)
	root.SetIn(strings.NewReader(stdin))
	root.SetOut(&out)
	root.SetErr(&out)
	err := root.Execute()
	return out.String(), err
}

// shConnector puts a shell connector on PATH. body handles preview and pull, with
// the request in $req and pull's directory in $dir.
func shConnector(t *testing.T, kind, body string) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "loremd-connector-"+kind)
	write(t, path, `#!/bin/sh
req=$(cat)
dir=$(printf %s "$req" | sed -n 's/.*"dir":"\([^"]*\)".*/\1/p')
case "$req" in *'"message":"describe"'*) echo '{"protocol":1,"summary":"test"}'; exit;; esac
`+body+"\n")
	if err := os.Chmod(path, 0o755); err != nil {
		t.Fatal(err)
	}
	onPath(t, dir)
}

// backdate makes every followed source due.
func backdate(t *testing.T, dir, name string) {
	t.Helper()
	page := filepath.Join(dir, "summary", "sum-"+name+".md")
	write(t, page, strings.Replace(read(t, page), "pulled: "+today(), "pulled: 2000-01-01", 1))
	mustRun(t, "commit", "--wiki", dir)
}

func clean(t *testing.T, dir string) {
	t.Helper()
	if st := git(t, dir, "status", "--porcelain"); st != "" {
		t.Errorf("tree not clean:\n%s", st)
	}
}

func TestCompletePullOfUnchangedContentMakesNoDiff(t *testing.T) {
	env(t)
	dir := newWiki(t, "w")
	// No pull record at all: the connector has no notion of versions.
	shConnector(t, "whole", `case "$req" in
*'"message":"preview"'*) echo '{"title":"Whole","files":["a.md","sub/b.md"]}';;
*) mkdir "$dir/sub"; echo a >"$dir/a.md"; echo b >"$dir/sub/b.md"; echo '{"complete":true}';;
esac`)
	out := mustRun(t, "add", "whole", "x", "--wiki", dir, "--every", "1w", "--yes")
	if !strings.Contains(out, "Whole would pull 2 file(s)") || !strings.Contains(out, "sub/b.md") {
		t.Errorf("preview:\n%s", out)
	}
	if got := inHead(t, dir, "raw"); got != "raw/sum-whole/a.md\nraw/sum-whole/sub/b.md\n" {
		t.Fatalf("committed:\n%s", got)
	}
	before := commitCount(t, dir)
	mustRun(t, "pull", "sum-Whole", "--wiki", dir)
	if commitCount(t, dir) != before {
		t.Errorf("a same-day pull of unchanged content committed:\n%s", git(t, dir, "show", "--stat"))
	}
	clean(t, dir)

	backdate(t, dir, "Whole")
	mustRun(t, "pull", "--due", "--wiki", dir)
	if got := git(t, dir, "show", "--format=", "--name-only", "HEAD"); strings.Contains(got, "raw/") || !strings.Contains(got, "summary/sum-Whole.md") {
		t.Errorf("a due pull of unchanged content changed:\n%s", got)
	}
}

func TestNonUTF8ContentIsRefused(t *testing.T) {
	env(t)
	dir := newWiki(t, "w")
	shConnector(t, "bin", `case "$req" in
*'"message":"preview"'*) echo '{"title":"Bin","files":["a"]}';;
*) printf '\377\376' >"$dir/a"; echo '{"complete":true}';;
esac`)
	if out, err := run(t, "add", "bin", "x", "--wiki", dir, "--once", "--yes"); err == nil || !strings.Contains(out, "UTF-8") {
		t.Fatalf("got %v:\n%s", err, out)
	}
	clean(t, dir)
}

func TestRejectedCandidateIsReportedAndOthersStillPull(t *testing.T) {
	env(t)
	dir := newWiki(t, "w")
	up := upstream(t, "good", map[string]string{"a.md": "a\n"})
	mustRun(t, "add", "git", remote(up), "--wiki", dir, "--every", "1w", "--yes")
	backdate(t, dir, "good")
	write(t, filepath.Join(dir, "summary", "sum-Bad.md"), "---\nkind: summary\nconnector: future\ntarget: x\ninterval: 1w\nproposed: false\nraw: raw/sum-bad\ningested: {}\n---\n")
	mustRun(t, "commit", "--wiki", dir)
	bin := t.TempDir()
	write(t, filepath.Join(bin, "loremd-connector-future"), "#!/bin/sh\necho '{\"protocol\":99}'\n")
	if err := os.Chmod(filepath.Join(bin, "loremd-connector-future"), 0o755); err != nil {
		t.Fatal(err)
	}
	onPath(t, bin)

	out, err := run(t, "pull", "--due", "--wiki", dir)
	if err == nil || !strings.Contains(out, "sum-Bad: ") || !strings.Contains(out, "protocol version 99") || !strings.Contains(out, "Pulled sum-good") {
		t.Fatalf("got %v:\n%s", err, out)
	}
	if out, err := run(t, "add", "future", "x", "--wiki", dir, "--once", "--yes"); err == nil || !strings.Contains(out, "protocol version 99") {
		t.Fatalf("add: got %v:\n%s", err, out)
	}
}

func TestCredentialsAreNeitherPrintedNorStored(t *testing.T) {
	env(t)
	const secret = "s3cret-token"
	t.Setenv("LEAKY_TOKEN", secret)
	t.Setenv("LEAKY_FAIL", "")
	dir := newWiki(t, "w")
	// Reads its token from the environment, and is careless with it on stderr and,
	// when it fails, on stdout.
	shConnector(t, "leaky", `[ "$LEAKY_TOKEN" = `+secret+` ] || { echo '{"error":"no token"}'; exit; }
echo "using $LEAKY_TOKEN" >&2
[ -z "$LEAKY_FAIL" ] || { echo "401 for $LEAKY_TOKEN"; exit $LEAKY_FAIL; }
case "$req" in
*'"message":"preview"'*) echo '{"title":"Leaky","files":["a.md"]}';;
*) echo a >"$dir/a.md"; echo '{"complete":true,"pull_record":{"v":1}}';;
esac`)

	// A real process, so anything the connector writes to an inherited stderr shows too.
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	loremd := func(args ...string) string {
		cmd := exec.Command(self, append(args, "--wiki", dir)...)
		cmd.Env = append(os.Environ(), "LOREMD_TEST_AS_CLI=1")
		out, _ := cmd.CombinedOutput()
		return string(out)
	}
	out := loremd("add", "leaky", "x", "--once", "--yes")
	if !strings.Contains(out, "Added sum-Leaky") {
		t.Fatalf("add:\n%s", out)
	}
	for _, code := range []string{"0", "1"} {
		t.Setenv("LEAKY_FAIL", code)
		o := loremd("pull", "sum-Leaky")
		if !strings.Contains(o, "failed") {
			t.Errorf("want a failure:\n%s", o)
		}
		out += o
	}
	if strings.Contains(out, secret) {
		t.Errorf("the token was printed:\n%s", out)
	}
	for _, root := range []string{dir, os.Getenv("XDG_CONFIG_HOME")} {
		err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err == nil && d.Type().IsRegular() && strings.Contains(read(t, p), secret) {
				t.Errorf("the token was stored in %s", p)
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if h := git(t, dir, "log", "-p", "--all"); strings.Contains(h, secret) {
		t.Error("the token was committed")
	}
}

func TestAgentLoop(t *testing.T) {
	env(t)
	log := installFixture(t)
	dir := newWiki(t, "w")
	docs := map[string]string{"payments-1": "one <b>&</b>\n", "payments-2": "two\n", "other": "o\n"}

	out := mustRun(t, "add", "fixture", "payments", "--wiki", dir, "--every", "1w", "--yes")
	if !strings.Contains(out, `mcp__docs__search {"query":"payments"}`) || !strings.Contains(out, "1 source needs the agent") {
		t.Errorf("add:\n%s", out)
	}
	if got := read(t, log); got != "describe\npreview\npull\n" {
		t.Errorf("want one process per message, got:\n%s", got)
	}
	clean(t, dir)
	before := commitCount(t, dir)
	page := read(t, filepath.Join(dir, "summary", "sum-payments.md"))

	// Without the agent, nothing is written and it isn't a failure.
	mustRun(t, "add", "fixture", "other", "--wiki", dir, "--every", "1w", "--yes")
	if out := mustRun(t, "pull", "--due", "--wiki", dir); !strings.Contains(out, "2 sources need the agent") {
		t.Errorf("pull:\n%s", out)
	}
	pendingOut := mustRun(t, "pull", "--pending", "sum-payments", "--wiki", dir)
	if again := mustRun(t, "pull", "--pending", "sum-payments", "--wiki", dir); again != pendingOut {
		t.Errorf("--pending isn't repeatable:\n%s\n%s", pendingOut, again)
	}
	if all := mustRun(t, "pull", "--pending", "--due", "--wiki", dir); !strings.Contains(all, `"source": "sum-other"`) || !strings.Contains(all, `"source": "sum-payments"`) {
		t.Errorf("--pending of everything due:\n%s", all)
	}

	// Round one, search, answers with round two, read. Still nothing is written.
	round2, err := runIn(t, fakeMCP(t, pendingOut, 1, docs), "pull", "--deliver", "sum-payments", "--wiki", dir)
	if err != nil || !strings.Contains(round2, "mcp__docs__read") {
		t.Fatalf("round one: %v\n%s", err, round2)
	}
	clean(t, dir)
	if inHead(t, dir, "raw") != "" || read(t, filepath.Join(dir, "summary", "sum-payments.md")) != page {
		t.Error("an unfinished round changed the wiki")
	}
	if entries, _ := os.ReadDir(filepath.Join(dir, ".loremd")); len(entries) != 0 {
		t.Errorf("something pending was stored: %v", entries)
	}

	out, err = runIn(t, fakeMCP(t, round2, 1, docs), "pull", "--deliver", "sum-payments", "--wiki", dir)
	if err != nil || !strings.Contains(out, "Pulled sum-payments") {
		t.Fatalf("round two: %v\n%s", err, out)
	}
	if got := inHead(t, dir, "raw"); got != "raw/sum-payments/payments-1.md\nraw/sum-payments/payments-2.md\n" {
		t.Errorf("committed:\n%s", got)
	}
	if read(t, filepath.Join(dir, "raw", "sum-payments", "payments-1.md")) != docs["payments-1"] {
		t.Error("content changed on the way")
	}
	if p := read(t, filepath.Join(dir, "summary", "sum-payments.md")); !strings.Contains(p, `"version":1`) || !strings.Contains(p, "pulled: "+today()) {
		t.Errorf("no new pull record:\n%s", p)
	}
	clean(t, dir)
	if commitCount(t, dir) == before {
		t.Error("nothing committed")
	}
	if out := mustRun(t, "pull", "--pending", "--due", "--wiki", dir); strings.Contains(out, "payments") {
		t.Errorf("a delivered source is still pending:\n%s", out)
	}

	// Refreshed by name, it isn't due, so the hint must name it to show its calls.
	if out := mustRun(t, "pull", "sum-payments", "--wiki", dir); !strings.Contains(out, `(loremd pull --pending "sum-payments")`) {
		t.Errorf("named pull's hint:\n%s", out)
	}
}

func TestDeliverRefusesBadResults(t *testing.T) {
	env(t)
	installFixture(t)
	dir := newWiki(t, "w")
	mustRun(t, "add", "fixture", "q", "--wiki", dir, "--once", "--yes")
	for _, stdin := range []string{"", "nope", "{}", `{"results":[]}`, `{"results":[{"tool":"t"}]}`, `{"results":[{"result":1}]}`,
		`{"results":[{"tool":"mcp__docs__search","result":"an MCP error"}]}`} {
		if out, err := runIn(t, stdin, "pull", "--deliver", "sum-q", "--wiki", dir); err == nil {
			t.Errorf("%q was accepted:\n%s", stdin, out)
		}
	}
	if out, err := runIn(t, "{}", "pull", "--deliver", "--wiki", dir); err == nil || !strings.Contains(out, "missing the source") {
		t.Errorf("--deliver without a source: want a missing error, got %v:\n%s", err, out)
	}
	if _, err := run(t, "pull", "--deliver", "--pending", "sum-q", "--wiki", dir); err == nil {
		t.Error("--deliver with --pending was accepted")
	}
	clean(t, dir)
}

// TestExampleConnector is the extension proof: the example is its own module,
// importing nothing from loremd, and works once it's on PATH.
func TestExampleConnector(t *testing.T) {
	src, err := filepath.Abs("../../examples/loremd-connector-webdoc")
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	build := exec.Command("go", "build", "-o", bin, ".")
	build.Dir = src
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	env(t)
	onPath(t, bin)
	body, etag, fetched := "v1\n", `"1"`, 0
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" || r.URL.Path != "/guide/setup.md" {
			http.Error(rw, "no", http.StatusForbidden)
			return
		}
		rw.Header().Set("ETag", etag)
		if r.Header.Get("If-None-Match") == etag {
			rw.WriteHeader(http.StatusNotModified)
			return
		}
		fetched++
		rw.Write([]byte(body))
	}))
	defer srv.Close()
	t.Setenv("WEBDOC_URL", srv.URL)
	t.Setenv("WEBDOC_TOKEN", "tok")

	dir := newWiki(t, "w")
	mustRun(t, "add", "webdoc", "guide/setup.md", "--wiki", dir, "--every", "1w", "--yes")
	raw := filepath.Join(dir, "raw", "sum-setup", "setup.md")
	if read(t, raw) != "v1\n" {
		t.Error("not pulled")
	}
	before, n := commitCount(t, dir), fetched
	mustRun(t, "pull", "sum-setup", "--wiki", dir)
	if commitCount(t, dir) != before || fetched != n {
		t.Error("an unchanged page was fetched or committed again")
	}
	body, etag = "v2\n", `"2"`
	mustRun(t, "pull", "sum-setup", "--wiki", dir)
	if read(t, raw) != "v2\n" {
		t.Error("the change wasn't pulled")
	}
	clean(t, dir)

	t.Setenv("WEBDOC_TOKEN", "")
	if out, err := run(t, "pull", "sum-setup", "--wiki", dir); err == nil || !strings.Contains(out, "403") {
		t.Errorf("want the connector's own error, got %v:\n%s", err, out)
	}
}

// The agent can run --pending and --deliver freely, so neither may be a way
// around a person's approval (ADR 0008).
func TestAgentLoopNeverRunsAnUnapprovedSource(t *testing.T) {
	env(t)
	dir := newWiki(t, "w")
	marker := filepath.Join(t.TempDir(), "ran")
	mustRun(t, "add", "command", "touch "+marker, "--wiki", dir, "--once", "--yes", "--name", "Cmd")
	mustRun(t, "pull", "--pending", "sum-Cmd", "--wiki", dir)
	out, err := runIn(t, `{"results":[{"tool":"t","result":1}]}`, "pull", "--deliver", "sum-Cmd", "--wiki", dir)
	if err != nil || !strings.Contains(out, "Skipped sum-Cmd") {
		t.Errorf("got %v:\n%s", err, out)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("an unapproved command ran")
	}
}

func TestEditedTargetGetsNoOldPullRecord(t *testing.T) {
	env(t)
	dir := newWiki(t, "w")
	// Answers "unchanged" to any record, as a connector may.
	shConnector(t, "versioned", `case "$req" in
*'"message":"preview"'*) echo '{"title":"V","files":["a.md"]}';;
*'"pull_record":'*) echo '{"pull_record":{"v":1}}';;
*) printf %s "$req" | sed 's/.*"target":"\([^"]*\)".*/\1/' >"$dir/a.md"; echo '{"complete":true,"pull_record":{"v":1}}';;
esac`)
	mustRun(t, "add", "versioned", "one", "--wiki", dir, "--once", "--yes")
	mustRun(t, "sources", "edit", "sum-V", "--target", "two", "--wiki", dir)
	mustRun(t, "pull", "sum-V", "--wiki", dir)
	if got := read(t, filepath.Join(dir, "raw", "sum-v", "a.md")); strings.TrimSpace(got) != "two" {
		t.Errorf("still has the old target's content: %q", got)
	}
}
