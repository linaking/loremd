package tui

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/linaking/loremd/v2/internal/wiki"
)

const esc = "\x1b]0;pwn\x07\x1b[2J\u009b"

func testModel(t *testing.T) *model {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(t.TempDir(), "git"))
	git := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=a", "-c", "user.email=a@b.c"}, args...)...).CombinedOutput(); err != nil {
			t.Fatal(string(out))
		}
	}
	write := func(path, content string) {
		t.Helper()
		full := filepath.Join(dir, path)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(wiki.ConfigFile, "id = \"x\"\n[[kinds]]\nname = \"entity\"\nabbreviation = \"ent\"\n[[kinds]]\nname = \"summary\"\nabbreviation = \"sum\"\n")
	write("raw/sum-rfc/rfc.md", "one\ntwo\nthe cited line"+esc+"\nfour\n")
	write("pages/sum-RFC.md", "---\nkind: summary\nconnector: file\nproposed: true\ninterval: once\nraw: raw/sum-rfc\npulled: 2026-12-01\n---\n# RFC\n\nAbout it.\n")
	write("pages/ent-Payments.md", `---
kind: entity
description: "bad \e]0;pwn\a text"
---
# Payments`+esc+`

Money moves through the [Ledger](ent-Ledger.md), see [docs](https://example.com/a).[^1]

## Rules

- [ ] a task
- It retries `+esc+`&#27;[8m.[^2]
- Cited without a line.[^3]
- Not in the shape.[^4]

| Field | Meaning | Notes |
|---|---|---|
| amount | the amount of money in minor units, such as cents or pence | never ever negative under any circumstances WIDE-END |

![Flow diagram](img/flow.png)

`+"```mermaid\ngraph TD; A-->B\n```"+`

$$
a_1 + \{b\}
$$

Nothing cites this.

[^1]: Source: [RFC](sum-RFC.md), raw/sum-rfc/rfc.md:3

[^2]: Stated by Ada <ada@example.com>, 2026-12-18

[^3]: Source: [RFC](sum-RFC.md)

[^4]: somebody said`+esc+`
`)
	write("pages/ent-Ledger.md", "---\nkind: entity\nparent: ent-Payments\n---\n# Ledger\n\nBack to [Payments](ent-Payments.md).\n")
	git("init", "-q")
	git("add", "-A")
	git("commit", "-qm", "x")
	w, err := wiki.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	m, err := newModel(w, "demo"+esc)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func press(m *model, keys ...string) {
	special := map[string]rune{"up": tea.KeyUp, "down": tea.KeyDown, "left": tea.KeyLeft, "right": tea.KeyRight, "enter": tea.KeyEnter, "tab": tea.KeyTab, "esc": tea.KeyEscape}
	for _, k := range keys {
		msg := tea.KeyPressMsg{Code: []rune(k)[0], Text: k}
		if code, ok := special[k]; ok {
			msg = tea.KeyPressMsg{Code: code}
		}
		m.Update(msg)
	}
}

var (
	sgrRE  = regexp.MustCompile("\x1b\\[[0-9;:]*m")
	osc8RE = regexp.MustCompile("\x1b\\]8;[^;\x07\x1b]*;[^\x07\x1b]*\x07")
)

// screen is what's shown, and fails on anything but styles, web links and text.
func screen(t *testing.T, m *model) string {
	t.Helper()
	s := m.content()
	rest := osc8RE.ReplaceAllString(sgrRE.ReplaceAllString(s, ""), "")
	if i := strings.IndexFunc(rest, func(r rune) bool { return unicode.IsControl(r) && r != '\n' || r >= 0xE0000 }); i >= 0 {
		t.Fatalf("control character on screen: %q", rest[max(i-30, 0):min(i+30, len(rest))])
	}
	for _, l := range strings.Split(s, "\n") {
		if w := ansi.StringWidth(l); w > m.width {
			t.Fatalf("line %d wide on a %d-column screen: %q", w, m.width, l)
		}
	}
	return ansi.Strip(s)
}

func want(t *testing.T, s string, parts ...string) {
	t.Helper()
	for _, p := range parts {
		if !strings.Contains(s, p) {
			t.Errorf("no %q in:\n%s", p, s)
		}
	}
}

func TestRead(t *testing.T) {
	m := testModel(t)
	m.Update(tea.WindowSizeMsg{Width: 140, Height: 60})
	want(t, screen(t, m), "Read", "demo", "Payments", "Ledger", "◇● RFC")
	m.visit("ent-Payments")

	// Everything renders.
	s := screen(t, m)
	want(t, s, "Money moves through the Ledger, see docs.¹", "Rules", "[ ] a task", "• It retries", "amount",
		"image: Flow diagram", "graph TD; A-->B", `a_1 + \{b\}`, "Citations", "entity · bad ]0;pwn text")

	for i, line := range m.doc.claims {
		if line < 0 {
			t.Errorf("claim %d isn't placed on the page", i)
		}
	}

	// Each claim moves the proof.
	proofs := [][]string{
		{"RFC", "proposed · file", "pulled 2026-12-01", "raw/sum-rfc/rfc.md:3", "▸ the cited line", "two", "four"},
		{"Stated by Ada", "on 2026-12-18"},
		{"RFC", "cites no raw line"},
		{"somebody said"},
		{"no citation"}, // the table row
		{"no citation"}, // the math
		{"no citation"},
	}
	for i, p := range proofs {
		if i > 0 {
			press(m, "down")
		}
		want(t, ansi.Strip(m.proof.View()), p...)
		screen(t, m)
	}
	want(t, ansi.Strip(m.proof.View()), "2 cited · 2 proposed", "3 uncited · 1 stated")

	// A wide table scrolls sideways, and the text around it stays.
	for range 20 {
		press(m, "right")
	}
	want(t, screen(t, m), "WIDE-END", "Money moves through")
	for range 20 {
		press(m, "left")
	}

	// Links, back and forward, backlinks, outline and both tree orders.
	press(m, "esc", "tab")
	for !strings.Contains(m.status, "ent-Ledger") {
		press(m, "tab")
	}
	press(m, "enter")
	want(t, screen(t, m), "Back to Payments.")
	press(m, "[")
	want(t, screen(t, m), "Money moves through")
	press(m, "]")
	want(t, screen(t, m), "Back to Payments.")
	press(m, "B")
	want(t, screen(t, m), "Backlinks", "→ Payments")
	press(m, "enter", "o")
	want(t, screen(t, m), "Outline", "Rules")
	press(m, "down", "enter")
	if m.claim != 1 {
		t.Errorf("claim after the outline: %d", m.claim)
	}
	press(m, "H")
	want(t, screen(t, m), "Payments")
	press(m, "?")
	want(t, screen(t, m), "tree by kind/parent", "last pull failed")

	// Only web links and images in the wiki are opened.
	var opened []string
	m.open = func(s string) error { opened = append(opened, s); return nil }
	for _, dest := range []string{"https://example.com/a", "img/flow.png", "../../etc/x.png", "run.sh", "file:///etc/passwd"} {
		m.openDest(dest)
	}
	if len(opened) != 1 {
		t.Errorf("opened %q", opened)
	}
}

func TestNarrow(t *testing.T) {
	m := testModel(t)
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 40})
	want(t, screen(t, m), "Payments")
	press(m, "down", "down", "enter") // the root, the entity kind, its first page
	if m.page == nil {
		t.Fatal("no page opened")
	}
	want(t, screen(t, m), "▸ RFC · proposed · raw/sum-rfc/rfc.md:3")
	press(m, "p")
	want(t, screen(t, m), "▸ the cited line", "stated")
	press(m, "t")
	want(t, screen(t, m), "Ledger")
	press(m, "esc")
	want(t, screen(t, m), "Money moves through")
}

func TestWideTablesKeepTheirWidth(t *testing.T) {
	long := strings.Repeat("word ", 20) + "END"
	for name, md := range map[string]string{
		"leading pipes": "| a | b |\n|---|---|\n| x | " + long + " |",
		"no pipes":      "a | b\n--|--\nx | " + long,
		"in a list":     "- item\n\n  | a | b |\n  |---|---|\n  | x | " + long + " |",
	} {
		r, err := render(strings.Split(md, "\n"), 0, nil, 40)
		if err != nil {
			t.Fatal(err)
		}
		if got := ansi.Strip(strings.Join(r.show(-1), "\n")); !strings.Contains(got, long) {
			t.Errorf("%s: squeezed:\n%s", name, got)
		}
	}
}
