package tui

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/linaking/loremd/v2/internal/wiki"
)

// maxMatches is how many lines of text a search lists.
const maxMatches = 50

// found is one result of a search.
type found struct {
	label string
	run   func() tea.Cmd
}

// finder is the search over pages, text and actions, open from any screen.
type finder struct {
	input textinput.Model
	texts map[string][]string // the lines of each page and raw file, by path
	paths []string            // of texts, in order
	items []found
	at    int
}

func (m *model) openFinder() tea.Cmd {
	if m.files == nil {
		m.files = m.loadFiles()
		m.buildFiles()
	}
	f := &finder{input: textinput.New(), texts: map[string][]string{}}
	f.input.Prompt = "find: "
	f.input.SetWidth(max(m.width-len(f.input.Prompt)-1, 1))
	for _, p := range m.files.paths {
		if !strings.HasPrefix(p, "pages/") && !strings.HasPrefix(p, "raw/") || m.inWiki(p) == "" {
			continue
		}
		if b, err := m.w.ReadFile(p); err == nil && utf8.Valid(b) {
			f.texts[p] = strings.Split(string(b), "\n")
			f.paths = append(f.paths, p)
		}
	}
	m.finder = f
	m.search()
	return f.input.Focus()
}

// search lists the pages whose name fits, then lines holding the text, then actions.
func (m *model) search() {
	f := m.finder
	q := f.input.Value()
	f.items, f.at = nil, 0
	if q != "" {
		for _, p := range m.pages {
			if fuzzy(p.Title, q) || fuzzy(p.Name, q) {
				f.items = append(f.items, found{"page    " + oneLine(p.Title), func() tea.Cmd {
					m.switchTo(screenRead)
					m.visit(p.Name)
					return nil
				}})
			}
		}
	}
	// A single letter is in most lines.
	if utf8.RuneCountInString(q) > 1 {
		low, matches := strings.ToLower(q), 0
	text:
		for _, p := range f.paths {
			for i, l := range f.texts[p] {
				if !strings.Contains(strings.ToLower(l), low) {
					continue
				}
				if matches++; matches > maxMatches {
					f.items = append(f.items, found{label: "        more lines match: type more"})
					break text
				}
				f.items = append(f.items, found{"text    " + oneLine(fmt.Sprintf("%s:%d %s", p, i+1, l)), func() tea.Cmd {
					m.goTo(p, i+1)
					return nil
				}})
			}
		}
	}
	for _, a := range m.actions() {
		if fuzzy(a.name, q) {
			f.items = append(f.items, found{fmt.Sprintf("action  %s  %s", a.name, faint.Render(a.key.Help().Key)), func() tea.Cmd {
				if a.screen >= 0 {
					m.switchTo(a.screen)
					// The page's own keys do nothing from the tree.
					if a.screen == screenRead && m.page != nil {
						m.focus = focusPage
					}
				}
				if a.key.Help().Key == keymap.Quit.Help().Key {
					return tea.Quit
				}
				return m.press(keyMsg(a.key.Keys()[0]))
			}})
		}
	}
}

// goTo opens a line of a file: a page at the claim there, or else the file.
func (m *model) goTo(path string, line int) {
	if i := slices.IndexFunc(m.pages, func(p wiki.Page) bool { return p.Path == path }); i >= 0 {
		m.switchTo(screenRead)
		m.visit(m.pages[i].Name)
		for n, c := range m.claims {
			if c.Line <= line {
				m.claim = n
			}
		}
		m.scrollToClaim()
		m.setProof()
		return
	}
	m.switchTo(screenFiles)
	m.files.filter.SetValue("")
	m.files.at = ""
	m.buildFiles()
	m.selectFile(path)
	m.files.focused = true
	m.preview(path, line)
}

type action struct {
	name   string
	key    key.Binding
	screen int // the screen it acts on, -1 for any
}

func (m *model) actions() []action {
	var out []action
	add := func(screen int, bindings ...key.Binding) {
		for _, b := range bindings {
			out = append(out, action{b.Help().Desc, b, screen})
		}
	}
	k := keymap
	add(-1, k.Read, k.Files, k.Sources, k.Help, k.Quit)
	add(screenSources, k.Add, k.PullDue, k.PullOne, k.Edit, k.Remove)
	add(screenRead, k.Tree, k.Proof, k.Outline, k.Backlinks, k.Order, k.Back, k.Forward, k.NextLink, k.PrevLink,
		k.Follow, k.Up, k.Down, k.PageUp, k.PageDown, k.Left, k.Right, k.Page, k.Open, k.Rename)
	add(screenFiles, k.Filter, k.Diff, k.Copy)
	out = append(out, action{"open file outside", k.Open, screenFiles})
	return out
}

// keyMsg is the key press a binding's key name stands for.
func keyMsg(name string) tea.KeyPressMsg {
	codes := map[string]rune{"up": tea.KeyUp, "down": tea.KeyDown, "left": tea.KeyLeft, "right": tea.KeyRight,
		"enter": tea.KeyEnter, "tab": tea.KeyTab, "esc": tea.KeyEscape, "pgup": tea.KeyPgUp, "pgdown": tea.KeyPgDown}
	var msg tea.KeyPressMsg
	if rest, ok := strings.CutPrefix(name, "shift+"); ok {
		msg.Mod, name = tea.ModShift, rest
	}
	if rest, ok := strings.CutPrefix(name, "ctrl+"); ok {
		msg.Mod, name = tea.ModCtrl, rest
	}
	switch code, ok := codes[name]; {
	case ok:
		msg.Code = code
	case name == "space":
		msg.Code, msg.Text = tea.KeySpace, " "
	default:
		msg.Code = []rune(name)[0]
		if msg.Mod == 0 {
			msg.Text = name
		}
	}
	return msg
}

func (m *model) pressFinder(msg tea.KeyPressMsg) tea.Cmd {
	f := m.finder
	switch msg.String() {
	case "esc", "ctrl+k":
		m.finder = nil
	case "up":
		f.at = max(f.at-1, 0)
	case "down":
		f.at = min(f.at+1, max(len(f.items)-1, 0))
	case "enter":
		if f.at < len(f.items) && f.items[f.at].run != nil {
			m.finder = nil
			return f.items[f.at].run()
		}
	default:
		return m.typeInFinder(msg)
	}
	return nil
}

func (m *model) typeInFinder(msg tea.Msg) tea.Cmd {
	f := m.finder
	before := f.input.Value()
	var cmd tea.Cmd
	f.input, cmd = f.input.Update(msg)
	if f.input.Value() != before {
		m.search()
	}
	return cmd
}

// paste goes to whichever text field has the focus.
func (m *model) paste(msg tea.PasteMsg) tea.Cmd {
	switch {
	case m.finder != nil:
		return m.typeInFinder(msg)
	case m.form != nil:
		return m.updateForm(msg)
	case m.typing():
		var cmd tea.Cmd
		m.files.filter, cmd = m.files.filter.Update(msg)
		m.buildFiles()
		return cmd
	}
	return nil
}

func (m *model) finderView(height int) string {
	f := m.finder
	lines := []string{f.input.View()}
	if len(f.items) == 0 {
		lines = append(lines, "nothing found")
	}
	// Keep the chosen result on screen.
	for i := max(f.at-height+2, 0); i < len(f.items); i++ {
		if i == f.at {
			lines = append(lines, cursor.Render("→ ")+f.items[i].label)
		} else {
			lines = append(lines, "  "+f.items[i].label)
		}
	}
	return pane(strings.Join(lines, "\n"), m.width, height)
}
