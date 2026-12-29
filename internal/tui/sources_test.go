package tui

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/linaking/loremd/v2/internal/wiki"
)

// drive presses a key and runs what it starts, until a pull is done.
func drive(m *model, k string) {
	_, cmd := m.Update(keyMsg(k))
	var run func(tea.Cmd)
	run = func(cmd tea.Cmd) {
		if cmd == nil {
			return
		}
		got := make(chan tea.Msg, 1)
		go func() { got <- cmd() }()
		var msg tea.Msg
		select {
		case msg = <-got:
		case <-time.After(200 * time.Millisecond):
			return
		}
		// A sequence's type is unexported.
		if v := reflect.ValueOf(msg); v.Kind() == reflect.Slice && v.Type().Elem() == reflect.TypeFor[tea.Cmd]() {
			for i := range v.Len() {
				run(v.Index(i).Interface().(tea.Cmd))
			}
			return
		}
		switch msg := msg.(type) {
		case nil, tea.WindowSizeMsg:
		default:
			_, next := m.Update(msg)
			run(next)
		}
	}
	run(cmd)
}

func TestSources(t *testing.T) {
	m := testModel(t)
	for _, args := range [][]string{{"config", "user.name", "a"}, {"config", "user.email", "a@b.c"}} {
		if out, err := exec.Command("git", append([]string{"-C", m.w.Root}, args...)...).CombinedOutput(); err != nil {
			t.Fatal(string(out))
		}
	}
	doc := filepath.Join(t.TempDir(), "doc.md")
	if err := os.WriteFile(doc, []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for title, target := range map[string]string{"Doc": doc, "Gone": doc + ".missing"} {
		if err := m.w.AddSource(title, &wiki.Source{SourceKind: "file", Target: target, Interval: "7d"}); err != nil {
			t.Fatal(err)
		}
	}
	os.WriteFile(filepath.Join(m.w.Root, ".gitignore"), []byte(".loremd/\n"), 0o644)
	os.WriteFile(filepath.Join(m.w.Root, "log.md"), nil, 0o644)
	for _, args := range [][]string{{"add", "-A"}, {"commit", "-qm", "sources"}} {
		if out, err := exec.Command("git", append([]string{"-C", m.w.Root}, args...)...).CombinedOutput(); err != nil {
			t.Fatal(string(out))
		}
	}
	m.reload()
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	press(m, "3")
	want(t, screen(t, m), "3 Sources", "SOURCE", "sum-Doc", "sum-Gone", "never", "◇ proposed")

	// A held lock is only removed by y, and names its holder.
	if err := m.w.Lock("elsewhere"); err != nil {
		t.Fatal(err)
	}
	press(m, "P")
	want(t, screen(t, m), "The wiki is locked by", "elsewhere")
	press(m, "enter") // no is the default
	if m.ask != nil || m.w.Lock("x") == nil {
		t.Fatal("enter removed the lock")
	}
	press(m, "P", "y")

	// Each approval is asked with what will be copied. Saying no pulls nothing from it.
	want(t, screen(t, m), "Approval needed: sum-Doc", doc)
	press(m, "n")
	want(t, screen(t, m), "Approval needed: sum-Gone")
	drive(m, "n")
	want(t, m.status, "not approved: sum-Doc, sum-Gone")
	if err := m.w.Lock("x"); err != nil {
		t.Fatal("the lock was kept:", err)
	}
	m.w.Unlock()

	// A source that fails is named and the others carry on.
	press(m, "P", "y")
	drive(m, "y")
	want(t, m.status, "failed: sum-Gone", "pulled sum-Doc")
	if m.job != nil || m.locked {
		t.Fatal("still busy after the pull")
	}
	m.table.SetCursor(1)
	want(t, screen(t, m), "✗ sum-Gone", "● 1", "last pull failed:")

	// Removing lists the links it would break, and keeps the source unless told.
	press(m, "1")
	m.visit("ent-Payments")
	press(m, "3")
	for i, s := range m.sources {
		if s.Name == "sum-RFC" {
			m.table.SetCursor(i)
		}
	}
	press(m, "x")
	want(t, screen(t, m), "Remove sum-RFC and raw/sum-rfc?", "would break", "ent-Payments")
	press(m, "n")
	if m.find("sum-RFC") == nil || m.locked {
		t.Fatal("n removed it or kept the lock")
	}
	press(m, "x", "y")
	if m.find("sum-RFC") != nil || m.locked {
		t.Errorf("not removed: %s", m.status)
	}
	press(m, "1")
	want(t, screen(t, m), "Money moves through")
}
