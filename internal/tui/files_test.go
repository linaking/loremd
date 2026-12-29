package tui

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// pendingModel is testModel with the raw file ingested, then changed, and another deleted.
func pendingModel(t *testing.T) *model {
	t.Helper()
	m := testModel(t)
	write := func(path, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(m.w.Root, path), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	commit := func() {
		t.Helper()
		for _, args := range [][]string{{"add", "-A"}, {"commit", "-qm", "y"}} {
			argv := append([]string{"-C", m.w.Root, "-c", "user.name=a", "-c", "user.email=a@b.c"}, args...)
			if out, err := exec.Command("git", argv...).CombinedOutput(); err != nil {
				t.Fatal(string(out))
			}
		}
	}
	hash := func(s string) string {
		sum := sha256.Sum256([]byte(s))
		return hex.EncodeToString(sum[:])[:12]
	}
	page, err := os.ReadFile(filepath.Join(m.w.Root, "pages/sum-RFC.md"))
	if err != nil {
		t.Fatal(err)
	}
	old, err := os.ReadFile(filepath.Join(m.w.Root, "raw/sum-rfc/rfc.md"))
	if err != nil {
		t.Fatal(err)
	}
	write("pages/sum-RFC.md", strings.Replace(string(page), "pulled:", "ingested:\n  rfc.md: "+hash(string(old))+"\n  gone.md: "+hash("bye\n")+"\npulled:", 1))
	write("raw/sum-rfc/gone.md", "bye\n")
	commit()
	if err := os.Remove(filepath.Join(m.w.Root, "raw/sum-rfc/gone.md")); err != nil {
		t.Fatal(err)
	}
	write("raw/sum-rfc/rfc.md", "one\ntwo\na new line"+esc+"\nfour\n")
	write("blob.bin", "a\x00b")
	commit()
	var errs error
	if m.sources, errs = m.w.Sources(); errs != nil {
		t.Fatal(errs)
	}
	return m
}

func preview(m *model) string { return ansi.Strip(m.files.view.GetContent()) }

func TestFiles(t *testing.T) {
	m := pendingModel(t)
	m.Update(tea.WindowSizeMsg{Width: 140, Height: 60})
	press(m, "2")
	want(t, screen(t, m), "2 Files", "loremd.toml", "rfc.md · changed", "gone.md · deleted", "ent-Payments.md", "blob.bin")
	if strings.Contains(screen(t, m), ".git/") {
		t.Error("git's folder is listed")
	}

	// Every file opens, and none puts a control character on screen.
	for _, p := range m.files.paths {
		if !m.selectFile(p) {
			t.Fatalf("%s isn't in the tree", p)
		}
		screen(t, m)
		if preview(m) == "" {
			t.Errorf("%s: no preview", p)
		}
	}
	m.selectFile("blob.bin")
	want(t, preview(m), "binary file, 3 bytes")

	// A changed file shows its diff and the claims citing it.
	m.selectFile("raw/sum-rfc/rfc.md")
	want(t, preview(m), "changed since it was last ingested", "-the cited line", "+a new line", "Cited by 1 claim(s)", "Payments")
	press(m, "v")
	want(t, preview(m), "3  a new line")
	if strings.Contains(preview(m), "-the cited line") {
		t.Error("v left the diff up")
	}
	m.selectFile("raw/sum-rfc/gone.md")
	want(t, preview(m), "deleted since", "-bye")

	// The filter takes letters that are keys elsewhere, including q.
	press(m, "/", "q")
	if m.files.filter.Value() != "q" {
		t.Errorf("filter is %q", m.files.filter.Value())
	}
	want(t, preview(m), "")
	press(m, "esc", "/", "b", "l", "b", "enter")
	want(t, screen(t, m), "blob.bin")
	if strings.Contains(screen(t, m), "loremd.toml") {
		t.Error("the filter kept loremd.toml")
	}
	press(m, "esc")
	want(t, screen(t, m), "loremd.toml")

	// Opening outside is only for what can't run.
	var opened []string
	m.open = func(s string) error { opened = append(opened, s); return nil }
	m.selectFile("blob.bin")
	m.Update(keyMsg("ctrl+o"))
	m.selectFile("pages/ent-Ledger.md")
	m.Update(keyMsg("ctrl+o"))
	if len(opened) != 1 {
		t.Errorf("opened %q", opened)
	}
}

func TestFind(t *testing.T) {
	m := pendingModel(t)
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 30})
	ctrlK := keyMsg("ctrl+k")
	find := func(q string) string {
		t.Helper()
		m.Update(ctrlK)
		for _, r := range q {
			m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
		}
		return screen(t, m)
	}

	want(t, find("ldgr"), "page    Ledger")
	press(m, "enter")
	want(t, screen(t, m), "Back to Payments.")

	want(t, find("retries"), "text    pages/ent-Payments.md:")
	press(m, "enter")
	if m.page.Name != "ent-Payments" || m.claim != 1 {
		t.Errorf("at %s claim %d", m.page.Name, m.claim)
	}

	want(t, find("a new line"), "text    raw/sum-rfc/rfc.md:3")
	press(m, "enter")
	want(t, screen(t, m), "3  a new line")

	// Every action is listed with its key, and runs from any screen.
	m.Update(ctrlK)
	var names []string
	for _, i := range m.finder.items {
		names = append(names, ansi.Strip(i.label))
	}
	want(t, strings.Join(names, "\n"), "outline  o", "backlinks  B", "filter files  /", "copy path  y", "quit  q")
	press(m, "esc")
	want(t, find("backlinks"), "action  backlinks")
	press(m, "enter")
	want(t, screen(t, m), "Backlinks")
}
