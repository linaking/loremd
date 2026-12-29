package cli_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/linaking/loremd/v2/internal/cli"
)

func TestSkillInstallWritesOneFile(t *testing.T) {
	want := read(t, "skill/SKILL.md") // before env leaves this directory
	env(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	path := filepath.Join(home, ".claude", "skills", "loremd", "SKILL.md")
	write(t, path, "an older copy")

	out := mustRun(t, "skill", "install") // needs no wiki
	if !strings.Contains(out, path) {
		t.Errorf("output doesn't name the file:\n%s", out)
	}
	if read(t, path) != want {
		t.Error("the older copy wasn't replaced with the skill")
	}
	files, err := os.ReadDir(filepath.Dir(path))
	if err != nil || len(files) != 1 {
		t.Errorf("want only SKILL.md, got %v, %v", files, err)
	}
}

func TestAddPrintOnlyPrints(t *testing.T) {
	env(t)
	installFixture(t)
	dir := newWiki(t, "w")
	out := mustRun(t, "add", "--print", "--wiki", dir)
	for _, want := range []string{"# Rules", "# Instructions: add a source", "- command: A shell command", "- fixture: A search", "--wiki '" + dir + "'"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	if strings.Contains(out, "{{") {
		t.Errorf("unfilled placeholder in:\n%s", out)
	}
	_, err := os.Stat(filepath.Join(dir, ".loremd", "lock"))
	if git(t, dir, "status", "--porcelain") != "" || commitCount(t, dir) != "1" || !os.IsNotExist(err) {
		t.Error("add --print changed the wiki or kept its lock")
	}
	// Ignoring the source would look like it was added.
	if _, err := run(t, "add", "file", "~/a.md", "--print", "--wiki", dir); err == nil {
		t.Error("add --print took a source and ignored it")
	}
}

var commandSpan = regexp.MustCompile("`(loremd [^`]+)`")

// An installed skill is a copy, so a command it names that doesn't exist fails far from here.
func TestDocumentsNameRealCommandsAndFlags(t *testing.T) {
	docs, err := filepath.Glob("instructions/*.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, doc := range append(docs, "skill/SKILL.md") {
		for _, m := range commandSpan.FindAllStringSubmatch(read(t, doc), -1) {
			words := strings.Fields(m[1])[1:]
			if strings.HasPrefix(words[0], "<") {
				continue
			}
			cmd, _, err := cli.NewRoot().Find(words)
			if err != nil || !cmd.HasParent() {
				t.Errorf("%s: no such command: %s", doc, m[1])
				continue
			}
			cmd.InitDefaultHelpFlag()
			for _, w := range words {
				if name, ok := strings.CutPrefix(w, "--"); ok && cmd.Flag(name) == nil {
					t.Errorf("%s: no flag --%s: %s", doc, name, m[1])
				}
			}
		}
	}
}
