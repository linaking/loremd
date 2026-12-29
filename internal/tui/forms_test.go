package tui

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	tea "charm.land/bubbletea/v2"
)

// TestRename renames the page being read with r, and keeps reading it.
func TestRename(t *testing.T) {
	m := testModel(t)
	for _, args := range [][]string{{"config", "user.name", "a"}, {"config", "user.email", "a@b.c"}, {"add", "-A"}, {"commit", "-qm", "pages"}} {
		if args[0] == "add" {
			os.WriteFile(filepath.Join(m.w.Root, ".gitignore"), []byte(".loremd/\n"), 0o644)
			os.WriteFile(filepath.Join(m.w.Root, "log.md"), nil, 0o644)
		}
		if out, err := exec.Command("git", append([]string{"-C", m.w.Root}, args...)...).CombinedOutput(); err != nil {
			t.Fatal(string(out))
		}
	}
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m.visit("ent-Payments")

	// esc gives up the form and the lock.
	press(m, "r")
	want(t, screen(t, m), "New title for ent-Payments")
	press(m, "esc")
	if m.form != nil || m.locked {
		t.Fatal("still renaming")
	}

	press(m, "r")
	drive(m, "Q") // a letter is text, not a key
	drive(m, "enter")
	if m.page == nil || m.page.Name != "ent-Q" || m.locked {
		t.Fatalf("not renamed: %s", m.status)
	}
}
