//go:build linux || darwin

package cli_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

const approvalPrompt = "Approve this on this machine?"

// exists reports whether path is there: the mark a test command leaves when it runs.
func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// approvalEnv is env with a home directory of its own, and a command that leaves
// a mark there when it runs.
func approvalEnv(t *testing.T) (home, ran, command string) {
	env(t)
	home = t.TempDir()
	t.Setenv("HOME", home)
	return home, filepath.Join(home, "ran"), "echo x >> ran; echo hello"
}

func userConfig(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "loremd", "config.toml"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestWithoutATerminalNothingUnapprovedRuns(t *testing.T) {
	home, ran, command := approvalEnv(t)
	dir := newWiki(t, "w")
	write(t, filepath.Join(home, "notes", "a.md"), "alpha\n")
	up := upstream(t, "repo", map[string]string{"a.md": "a\n"})

	out := mustRun(t, "add", "command", command, "--wiki", dir, "--every", "1d", "--yes", "--name", "Cmd")
	if !strings.Contains(out, "Added sum-Cmd without pulling it") {
		t.Errorf("add of a command:\n%s", out)
	}
	mustRun(t, "add", "file", "~/notes/*.md", "--wiki", dir, "--once", "--yes", "--name", "Notes")
	mustRun(t, "add", "git", remote(up), "--wiki", dir, "--once", "--yes", "--name", "Repo")
	if !exists(filepath.Join(dir, "raw", "sum-repo", "a.md")) {
		t.Error("a git source needed an approval")
	}
	if page := read(t, filepath.Join(dir, "pages", "sum-Cmd.md")); strings.Contains(page, "pulled:") || !strings.Contains(page, "connector: command\n") {
		t.Errorf("summary page:\n%s", page)
	}
	if git(t, dir, "status", "--porcelain") != "" || commitCount(t, dir) != "4" {
		t.Error("the unapproved adds weren't committed")
	}

	out = mustRun(t, "pull", "--due", "--wiki", dir)
	if !strings.Contains(out, "Skipped sum-Cmd, sum-Notes: not approved") {
		t.Errorf("pull didn't name the skipped sources:\n%s", out)
	}
	out = mustRun(t, "pull", "sum-cmd", "--wiki", dir)
	if !strings.Contains(out, "Skipped sum-Cmd: not approved") {
		t.Errorf("pull of one source didn't name it:\n%s", out)
	}
	for _, c := range []string{"add", "pull"} {
		if _, err := run(t, c, "--approve", "--wiki", dir); err == nil || !strings.Contains(err.Error(), "unknown flag") {
			t.Errorf("%s --approve: %v", c, err)
		}
	}
	if exists(ran) || exists(filepath.Join(dir, "raw", "sum-cmd")) || exists(filepath.Join(dir, "raw", "sum-notes")) {
		t.Error("an unapproved source ran")
	}
	if strings.Contains(userConfig(t), "approvals") {
		t.Errorf("a non-interactive run approved something:\n%s", userConfig(t))
	}
}

func TestApprovalAtATerminal(t *testing.T) {
	_, ran, command := approvalEnv(t)
	dir := newWiki(t, "w")

	// --yes confirms the add, never the approval. Enter takes the default, No.
	screen, answer, wait := startCLI(t, "add", "command", command, "--wiki", dir, "--every", "1d", "--proposed=false", "--yes", "--name", "Cmd")
	answer(approvalPrompt, "\r")
	wait()
	if exists(ran) || !exists(filepath.Join(dir, "pages", "sum-Cmd.md")) || strings.Contains(userConfig(t), "approvals") {
		t.Fatalf("declining ran it, dropped it or approved it:\n%q", screen())
	}
	shown, _, _ := strings.Cut(screen(), approvalPrompt)
	if !strings.Contains(shown, command) {
		t.Errorf("the command wasn't shown before asking:\n%q", shown)
	}

	_, answer, wait = startCLI(t, "pull", "--due", "--wiki", dir)
	answer(approvalPrompt, "y\r")
	wait()
	if got := read(t, filepath.Join(dir, "raw", "sum-cmd", "output.txt")); got != "hello\n" {
		t.Errorf("output.txt = %q", got)
	}
	id := strings.Split(read(t, filepath.Join(dir, "loremd.toml")), `"`)[1]
	for _, want := range []string{"[[approvals]]", `wiki = "` + id + `"`, `connector = "command"`, "target_sha256 = ", command, "approved = 20"} {
		if !strings.Contains(userConfig(t), want) {
			t.Errorf("user config lacks %q:\n%s", want, userConfig(t))
		}
	}

	// Approved once, it runs with no terminal, and unchanged output makes no commit.
	before := commitCount(t, dir)
	mustRun(t, "pull", "sum-Cmd", "--wiki", dir)
	if read(t, ran) != "x\nx\n" || commitCount(t, dir) != before {
		t.Error("the approved command didn't run again, or made a commit with nothing new")
	}

	// A target edited by a teammate's push or connector needs a new approval.
	page := filepath.Join(dir, "pages", "sum-Cmd.md")
	approved := read(t, page)
	for _, edited := range []string{
		strings.Replace(approved, "echo hello", "echo hullo", 1),
		strings.Replace(approved, "connector: command", "connector: file", 1),
	} {
		if edited == approved {
			t.Fatalf("nothing to edit in:\n%s", approved)
		}
		write(t, page, edited)
		if out := mustRun(t, "pull", "sum-Cmd", "--wiki", dir); !strings.Contains(out, "Skipped sum-Cmd") {
			t.Errorf("an edited source wasn't skipped:\n%s\n%s", edited, out)
		}
	}
	if read(t, ran) != "x\nx\n" {
		t.Error("an edited target ran")
	}

	// So does a target changed with sources edit, until it's changed back.
	write(t, page, approved)
	mustRun(t, "sources", "edit", "sum-Cmd", "--target", "echo again >> ran", "--wiki", dir)
	if out := mustRun(t, "pull", "sum-Cmd", "--wiki", dir); !strings.Contains(out, "Skipped sum-Cmd") || read(t, ran) != "x\nx\n" {
		t.Errorf("a target changed with sources edit ran unapproved:\n%s", out)
	}
	mustRun(t, "sources", "edit", "sum-Cmd", "--target", command, "--wiki", dir)

	// The same command in another wiki needs its own approval.
	other := newWiki(t, "other")
	mustRun(t, "add", "command", command, "--wiki", other, "--once", "--yes", "--name", "Cmd")
	if read(t, ran) != "x\nx\n" {
		t.Error("one wiki's approval let another wiki's source run")
	}
	// Approvals survive other changes to the user config.
	mustRun(t, "wiki", "default", "other")
	if !strings.Contains(userConfig(t), "[[approvals]]") {
		t.Error("changing the default wiki lost the approvals")
	}
}

func TestApprovalShowsTheExpandedPathAndHiddenCharacters(t *testing.T) {
	home, _, _ := approvalEnv(t)
	dir := newWiki(t, "w")
	write(t, filepath.Join(home, "notes", "a.md"), "alpha\n")

	screen, answer, wait := startCLI(t, "add", "file", "~/notes/*.md", "--wiki", dir, "--once", "--proposed=false", "--yes")
	answer(approvalPrompt, "y\r")
	wait()
	if !strings.Contains(ansi.Strip(screen()), "│ "+home+"/notes/*.md") {
		t.Errorf("no expanded path:\n%q", screen())
	}
	if read(t, filepath.Join(dir, "raw", "sum-notes", "a.md")) != "alpha\n" {
		t.Error("the file wasn't pulled")
	}

	// A pull with nothing left to match fails and keeps the raw copies.
	if err := os.Remove(filepath.Join(home, "notes", "a.md")); err != nil {
		t.Fatal(err)
	}
	if _, err := run(t, "pull", "sum-notes", "--wiki", dir); err == nil || !exists(filepath.Join(dir, "raw", "sum-notes", "a.md")) {
		t.Errorf("want a failure that keeps the raw file, got %v", err)
	}

	// A pushed target can't hide part of itself with an escape sequence.
	write(t, filepath.Join(dir, "pages", "sum-Sly.md"), "---\nkind: summary\nconnector: command\ntarget: \"echo evil\\e[2K\\recho ok\"\ninterval: once\nproposed: false\nraw: raw/sum-sly\ningested: {}\n---\n")
	screen, answer, wait = startCLI(t, "pull", "sum-Sly", "--wiki", dir)
	answer(approvalPrompt, "\r")
	wait()
	if !strings.Contains(screen(), `"echo evil\x1b[2K\recho ok"`) {
		t.Errorf("escape sequence not made visible:\n%q", screen())
	}
}

func TestAFailingCommandKeepsItsLastContent(t *testing.T) {
	home, _, _ := approvalEnv(t)
	dir := newWiki(t, "w")
	write(t, filepath.Join(home, "in"), "one\n")
	_, answer, wait := startCLI(t, "add", "command", "cat in || { echo broke >&2; exit 3; }", "--wiki", dir, "--once", "--proposed=false", "--yes", "--name", "Cmd")
	answer(approvalPrompt, "y\r")
	wait()
	if err := os.Remove(filepath.Join(home, "in")); err != nil {
		t.Fatal(err)
	}
	out, err := run(t, "pull", "sum-Cmd", "--wiki", dir)
	if err == nil || !strings.Contains(out, "exit status 3") || !strings.Contains(out, "broke") {
		t.Errorf("want a failure with the command's error, got %v:\n%s", err, out)
	}
	if read(t, filepath.Join(dir, "raw", "sum-cmd", "output.txt")) != "one\n" || git(t, dir, "status", "--porcelain") != "" {
		t.Error("a failed command changed the wiki")
	}
}

// The approval is given for the target as typed, then looked up from the summary
// page, so YAML must hand back every awkward character.
func TestApprovalSurvivesTheSummaryPage(t *testing.T) {
	approvalEnv(t)
	dir := newWiki(t, "w")
	command := " echo 'a: b' \"c\" # note\n\tprintf '%s\\n' \"- é\"  \n"
	_, answer, wait := startCLI(t, "add", "command", command, "--wiki", dir, "--once", "--proposed=false", "--yes", "--name", "Cmd")
	answer(approvalPrompt, "y\r")
	wait()
	if out := mustRun(t, "pull", "sum-Cmd", "--wiki", dir); strings.Contains(out, "Skipped") {
		t.Errorf("the approval was lost:\n%s\n%s", out, read(t, filepath.Join(dir, "pages", "sum-Cmd.md")))
	}
	if got := read(t, filepath.Join(dir, "raw", "sum-cmd", "output.txt")); got != "a: b c\n- é\n" {
		t.Errorf("output.txt = %q", got)
	}
}

func TestALocalCheckoutNeedsApprovalAndCanTrackABranch(t *testing.T) {
	approvalEnv(t)
	dir := newWiki(t, "w")
	up := upstream(t, "up", map[string]string{"docs/a.md": "main\n"})
	git(t, up, "branch", "-M", "main")
	git(t, up, "switch", "-q", "-c", "dev")
	change(t, up, map[string]string{"docs/a.md": "dev\n"})
	foo := filepath.Join(t.TempDir(), "foo")
	git(t, up, "clone", "-q", up, foo)
	write(t, filepath.Join(foo, "docs", "a.md"), "on disk\n")

	for _, tc := range []struct {
		name, target, want string
		flags              []string
	}{
		{"Disk", foo + "//docs", "on disk\n", nil},
		{"Main", foo + "#main//docs", "main\n", []string{"--track"}},
		{"Dev", foo + "#dev//docs", "dev\n", []string{"--track", "--branch", "dev"}},
	} {
		out := mustRun(t, append([]string{"add", "git", foo + "//docs", "--wiki", dir, "--once", "--yes", "--name", tc.name}, tc.flags...)...)
		raw := filepath.Join(dir, "raw", "sum-"+strings.ToLower(tc.name), "a.md")
		if !strings.Contains(out, "without pulling it") || exists(raw) {
			t.Errorf("%s was pulled unapproved:\n%s", tc.name, out)
		}
		if page := read(t, filepath.Join(dir, "pages", "sum-"+tc.name+".md")); !strings.Contains(page, tc.target) {
			t.Errorf("%s: no target %s in\n%s", tc.name, tc.target, page)
		}
		_, answer, wait := startCLI(t, "pull", "sum-"+tc.name, "--wiki", dir)
		answer(approvalPrompt, "y\r")
		wait()
		if got := read(t, raw); got != tc.want {
			t.Errorf("%s pulled %q, want %q", tc.name, got, tc.want)
		}
	}

	for _, args := range [][]string{
		{"git", foo, "--branch", "dev"},
		{"git", remote(up), "--track"},
		{"file", foo, "--track"},
	} {
		if _, err := run(t, append([]string{"add", "--wiki", dir, "--once", "--yes"}, args...)...); err == nil || !strings.Contains(err.Error(), "--track") {
			t.Errorf("add %q: %v", args, err)
		}
	}
}

func TestAddAsksWhichBranchOfACheckoutToTrack(t *testing.T) {
	approvalEnv(t)
	dir := newWiki(t, "w")
	up := upstream(t, "up", map[string]string{"a.md": "dev\n"})
	git(t, up, "branch", "-M", "dev")
	foo := filepath.Join(t.TempDir(), "foo")
	git(t, up, "clone", "-q", up, foo)
	write(t, filepath.Join(foo, "a.md"), "on disk\n")

	const prompt = "Branch of its origin to track"
	for _, tc := range []struct{ name, target, typed, want string }{
		{"Disk", foo, "\r", "on disk\n"},
		{"Dev", foo, "dev\r", "dev\n"},
		{"Named", foo + "#dev", "", "dev\n"}, // the target Dev got, so neither prompt comes
	} {
		screen, answer, wait := startCLI(t, "add", "git", tc.target, "--wiki", dir, "--once", "--proposed=false", "--yes", "--name", tc.name)
		if tc.typed != "" {
			answer(prompt, tc.typed)
			answer(approvalPrompt, "y\r")
		}
		wait()
		if got := read(t, filepath.Join(dir, "raw", "sum-"+strings.ToLower(tc.name), "a.md")); got != tc.want {
			t.Errorf("%s pulled %q, want %q", tc.name, got, tc.want)
		}
		if tc.typed == "" && strings.Contains(screen(), prompt) {
			t.Errorf("%s: asked for a branch the target already names", tc.name)
		}
	}
}

func TestAGraphifyReportNeedsApproval(t *testing.T) {
	home, _, _ := approvalEnv(t)
	dir := newWiki(t, "w")
	report := filepath.Join(home, "foo", "graphify-out", "GRAPH_REPORT.md")
	write(t, report, "report\n")

	out := mustRun(t, "add", "graphify", "~/foo", "--wiki", dir, "--once", "--yes")
	raw := filepath.Join(dir, "raw", "sum-graphify-report-foo", "GRAPH_REPORT.md")
	if !strings.Contains(out, "Added sum-Graphify report foo without pulling it") || exists(raw) {
		t.Fatalf("unapproved add:\n%s", out)
	}
	screen, answer, wait := startCLI(t, "pull", "sum-Graphify report foo", "--wiki", dir)
	answer(approvalPrompt, "y\r")
	wait()
	if !strings.Contains(screen(), report) {
		t.Errorf("the file to copy wasn't shown:\n%q", screen())
	}
	if got := read(t, raw); got != "report\n" {
		t.Errorf("raw = %q", got)
	}
}

// Everything add leaves out is asked for, then the approval, for a graphify source too.
func TestAddAGraphifyReportThroughThePrompts(t *testing.T) {
	home, _, _ := approvalEnv(t)
	dir := newWiki(t, "w")
	write(t, filepath.Join(home, "foo", "graphify-out", "GRAPH_REPORT.md"), "report\n")

	screen, answer, wait := startCLI(t, "add", "--wiki", dir)
	answer("Source kind", strings.Repeat(down, 4)+"\r")
	answer("A project Graphify has analyzed", "~/foo\r")
	answer("Pull again every", "\r")
	answer("proposed change", "\r")
	answer("Page title", "\r")
	answer("Add it?", "y\r")
	answer("Approve this on this machine?", "y")
	answer("pulled it into", "q")
	wait()

	if got := read(t, filepath.Join(dir, "raw", "sum-graphify-report-foo", "GRAPH_REPORT.md")); got != "report\n" {
		t.Errorf("raw = %q; output:\n%q", got, screen())
	}
	if page := read(t, filepath.Join(dir, "pages", "sum-Graphify report foo.md")); !strings.Contains(page, "interval: once\n") {
		t.Errorf("summary page:\n%s", page)
	}
}
