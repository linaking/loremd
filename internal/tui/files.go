package tui

import (
	"bytes"
	"fmt"
	"io/fs"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textinput"
	"charm.land/bubbles/v2/tree"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/linaking/loremd/v2/internal/wiki"
)

const (
	screenRead = iota
	screenFiles
	screenSources
)

const filesWidth = 40

var (
	added   = lipgloss.NewStyle().Foreground(lipgloss.Green)
	removed = lipgloss.NewStyle().Foreground(lipgloss.Red)
)

// What another app is trusted to open: none of these run when opened.
var openExts = map[string]bool{".md": true, ".txt": true, ".pdf": true, ".csv": true, ".json": true, ".toml": true}

// citing is a claim that cites a raw file.
type citing struct {
	page       wiki.Page
	line, cite int    // the claim's line in the page, and the cited raw line
	text       string // the claim's line as written
}

// files is the Files screen.
type files struct {
	paths   []string // every file, wiki-relative
	raw     map[string]wiki.RawFile
	cited   map[string][]citing
	tree    tree.Model
	view    viewport.Model // the preview
	filter  textinput.Model
	at      string // the previewed file
	line    int    // the line to show first, 0 for the top
	content bool   // show a pending file's content, not its diff
	focused bool   // the preview has the focus, not the tree
}

// loadFiles lists the wiki's files. git's folder and loremd's per-machine one aren't part of it.
func (m *model) loadFiles() *files {
	f := &files{raw: map[string]wiki.RawFile{}, cited: map[string][]citing{}, view: viewport.New(), filter: textinput.New()}
	f.view.KeyMap = viewport.KeyMap{}
	f.filter.Prompt = "/"
	err := filepath.WalkDir(m.w.Root, func(full string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if full != m.w.Root && (d.Name() == ".git" || d.Name() == ".loremd") {
				return fs.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(m.w.Root, full)
		f.paths = append(f.paths, filepath.ToSlash(rel))
		return err
	})
	if err != nil {
		m.status = oneLine(err.Error())
	}
	raw, err := m.w.RawStatus(m.sources)
	if err != nil {
		m.status = oneLine(err.Error())
	}
	for _, r := range raw {
		f.raw[r.Path] = r
		if r.Status == "deleted" && !slices.Contains(f.paths, r.Path) {
			f.paths = append(f.paths, r.Path)
		}
	}
	slices.Sort(f.paths)
	for _, p := range m.pages {
		lines, _, claims, err := m.w.ReadPage(p, m.sources)
		if err != nil {
			continue // lint reports it
		}
		for _, c := range claims {
			for _, x := range c.Cites {
				if x.Raw != "" {
					f.cited[x.Raw] = append(f.cited[x.Raw], citing{p, c.Line, x.Line, lines[c.Line-1]})
				}
			}
		}
	}
	return f
}

// fuzzy reports whether the letters of pattern come in s, in order, ignoring case.
func fuzzy(s, pattern string) bool {
	want := []rune(strings.ToLower(pattern))
	for _, r := range strings.ToLower(s) {
		if len(want) > 0 && r == want[0] {
			want = want[1:]
		}
	}
	return len(want) == 0
}

func (m *model) buildFiles() {
	f := m.files
	root := tree.Root(entry{label: m.name})
	dirs := map[string]*tree.Node{".": root}
	var dir func(p string) *tree.Node
	dir = func(p string) *tree.Node {
		if n, ok := dirs[p]; ok {
			return n
		}
		n := tree.Root(entry{label: oneLine(path.Base(p)) + "/"})
		dirs[p] = n
		dir(path.Dir(p)).Child(n)
		return n
	}
	first := ""
	for _, p := range f.paths {
		if !fuzzy(p, f.filter.Value()) {
			continue
		}
		if first == "" {
			first = p
		}
		label := oneLine(path.Base(p))
		if s := f.raw[p].Status; s != "" {
			label = pendingMark + " " + label + " · " + s
		}
		dir(path.Dir(p)).Child(entry{label, p}) // a plain value is a leaf, with no fold mark
	}
	f.tree = newTree(root, filesWidth, max(m.bodyHeight(), 1))
	m.layoutFiles()
	if !m.selectFile(f.at) && !m.selectFile(first) {
		m.preview("", 0)
	}
}

// selectFile puts the tree's cursor on a file and previews it.
func (m *model) selectFile(p string) bool {
	for _, n := range m.files.tree.AllNodes() {
		if e, ok := n.GivenValue().(entry); ok && p != "" && e.page == p {
			m.files.tree.SetYOffset(n.YOffset())
			if m.files.at != p {
				m.preview(p, 0)
			}
			return true
		}
	}
	return false
}

func (m *model) layoutFiles() {
	f := m.files
	if f == nil || m.width == 0 {
		return
	}
	h, treeW, viewW := m.bodyHeight(), filesWidth, m.width-filesWidth-1
	if m.narrow() {
		treeW, viewW = m.width, m.width
	}
	f.tree.SetSize(treeW, h)
	f.view.SetWidth(viewW)
	f.view.SetHeight(h)
	f.filter.SetWidth(max(m.width-2, 1))
	m.showPreview()
}

// preview shows a file, from a line of it when line isn't 0.
func (m *model) preview(p string, line int) {
	f := m.files
	f.at, f.line, f.content = p, line, line > 0
	m.showPreview()
}

// showPreview lays out the previewed file for the pane's width.
func (m *model) showPreview() {
	f := m.files
	width := f.view.Width()
	if width <= 0 {
		return
	}
	var out []string
	top := 0
	add := func(style lipgloss.Style, prefix, s string) {
		for i, l := range strings.Split(ansi.Wrap(clean(s), max(width-len(prefix), 1), ""), "\n") {
			if i > 0 {
				prefix = strings.Repeat(" ", len(prefix))
			}
			out = append(out, style.Render(prefix+l))
		}
	}
	plain := lipgloss.NewStyle()
	if f.at != "" {
		r := f.raw[f.at]
		add(title, "", oneLine(f.at))
		diff := ""
		var err error
		switch r.Status {
		case "":
		case "new":
			add(plain, "", pendingMark+" new: never ingested")
		default:
			add(plain, "", pendingMark+" "+r.Status+" since it was last ingested")
			if diff, err = m.w.PendingDiff(r); err != nil {
				add(plain, "", oneLine(err.Error()))
			} else if diff == "" && r.Status != "partly ingested" {
				add(plain, "", "the ingested version isn't in git history")
			}
		}
		if c := f.cited[f.at]; len(c) > 0 {
			out = append(out, "", bold.Render(fmt.Sprintf("Cited by %d claim(s)", len(c))))
			for _, x := range c {
				add(plain, "  ", fmt.Sprintf("%s:%d → line %d: %s", oneLine(x.page.Title), x.line, x.cite, oneLine(x.text)))
			}
		}
		out = append(out, "")
		switch {
		case diff != "" && !f.content:
			add(faint, "", "diff from the ingested version · v shows the content")
			for _, l := range strings.Split(strings.TrimSuffix(diff, "\n"), "\n") {
				style := plain
				switch {
				case strings.HasPrefix(l, "+"):
					style = added
				case strings.HasPrefix(l, "-"):
					style = removed
				case strings.HasPrefix(l, "@@"):
					style = faint
				}
				add(style, "", l)
			}
		case r.Status == "deleted":
			add(plain, "", "the file is gone")
		case m.inWiki(f.at) == "":
			add(plain, "", "not a file in the wiki, so it isn't read")
		default:
			b, err := m.w.ReadFile(f.at)
			switch {
			case err != nil:
				add(plain, "", oneLine(err.Error()))
			case bytes.IndexByte(b, 0) >= 0 || !utf8.Valid(b):
				add(plain, "", fmt.Sprintf("binary file, %d bytes · ctrl+o opens it outside", len(b)))
			default:
				lines := strings.Split(strings.TrimSuffix(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n"), "\n")
				digits := len(fmt.Sprint(len(lines)))
				for i, l := range lines {
					if i+1 == f.line {
						top = len(out)
					}
					add(plain, fmt.Sprintf("%*d  ", digits, i+1), l)
				}
			}
		}
	}
	f.view.SetContentLines(out)
	f.view.SetYOffset(top)
}

func (m *model) switchTo(screen int) {
	m.screen, m.over = screen, nil
	if screen == screenSources {
		m.loadSources()
	}
	if screen == screenFiles && m.files == nil {
		m.files = m.loadFiles()
		m.buildFiles()
		if m.page != nil {
			m.selectFile(m.page.Path)
		}
	}
	m.layout()
}

func (m *model) pressFiles(msg tea.KeyPressMsg) tea.Cmd {
	f := m.files
	is := func(b key.Binding) bool { return key.Matches(msg, b) }
	switch {
	case is(keymap.Filter):
		f.focused = false
		return f.filter.Focus()
	case is(keymap.Page):
		if f.focused {
			f.focused = false
		} else if f.filter.Value() != "" {
			f.filter.SetValue("")
			m.buildFiles()
		}
	case is(keymap.Diff):
		f.content, f.line = !f.content, 0
		m.showPreview()
	case is(keymap.Copy):
		if f.at != "" {
			m.status = "copied " + oneLine(f.at)
			return tea.SetClipboard(f.at)
		}
	case is(keymap.Open):
		ext := strings.ToLower(path.Ext(f.at))
		if full := m.inWiki(f.at); full != "" && (imageExts[ext] || openExts[ext]) {
			m.opened(full)
		} else {
			m.status = "can't open " + oneLine(f.at)
		}
	case is(keymap.NextLink):
		f.focused = !f.focused
	case f.focused:
		switch {
		case is(keymap.Up):
			f.view.ScrollUp(1)
		case is(keymap.Down):
			f.view.ScrollDown(1)
		case is(keymap.PageUp):
			f.view.PageUp()
		case is(keymap.PageDown):
			f.view.PageDown()
		}
	default:
		switch {
		case is(keymap.Up):
			f.tree.Up()
		case is(keymap.Down):
			f.tree.Down()
		case is(keymap.PageUp):
			f.tree.PageUp()
		case is(keymap.PageDown):
			f.tree.PageDown()
		case is(keymap.Left):
			f.tree.CloseCurrentNode()
		case is(keymap.Right):
			f.tree.OpenCurrentNode()
		}
		n := f.tree.NodeAtCurrentOffset()
		if n == nil {
			return nil
		}
		e, ok := n.GivenValue().(entry)
		if ok && e.page != "" && e.page != f.at {
			m.preview(e.page, 0)
		}
		if is(keymap.Follow) {
			if ok && e.page != "" {
				f.focused = true
			} else {
				f.tree.ToggleCurrentNode()
			}
		}
	}
	return nil
}

func (m *model) pressFilter(msg tea.KeyPressMsg) tea.Cmd {
	f := m.files
	switch {
	case key.Matches(msg, keymap.Page):
		f.filter.SetValue("")
		f.filter.Blur()
	case key.Matches(msg, keymap.Follow):
		f.filter.Blur()
		return nil
	default:
		var cmd tea.Cmd
		f.filter, cmd = f.filter.Update(msg)
		m.buildFiles()
		return cmd
	}
	m.buildFiles()
	return nil
}

func (m *model) filesView(height int) string {
	f := m.files
	list := f.tree.View()
	if f.filter.Focused() || f.filter.Value() != "" {
		list = f.filter.View() + "\n" + list
	}
	view := pane(f.view.View(), f.view.Width(), height)
	switch {
	case !m.narrow():
		sep := faint.Render(strings.TrimSuffix(strings.Repeat("│\n", height), "\n"))
		return lipgloss.JoinHorizontal(lipgloss.Top, pane(list, filesWidth, height), sep, view)
	case f.focused:
		return view
	}
	return pane(list, m.width, height)
}

// filesKeys is the Files screen's footer.
type filesKeys struct{}

// filesBindings are the shared keys, described for this screen.
func filesBindings() keys {
	k := keymap
	k.Up.SetHelp("↑/k", "up")
	k.Down.SetHelp("↓/j", "down")
	k.Follow.SetHelp("⏎", "read")
	k.NextLink.SetHelp("tab", "tree/preview")
	k.Page.SetHelp("esc", "back to tree")
	return k
}

func (filesKeys) ShortHelp() []key.Binding {
	k := filesBindings()
	return []key.Binding{k.Up, k.Down, k.Follow, k.Filter, k.Diff, k.Copy, k.Open, k.Find, k.Help, k.Quit}
}

func (filesKeys) FullHelp() [][]key.Binding {
	k := filesBindings()
	return [][]key.Binding{
		{k.Up, k.Down, k.PageUp, k.PageDown, k.Follow},
		{k.Left, k.Right, k.NextLink, k.Page, k.Filter},
		{k.Diff, k.Copy, k.Open, k.Help, k.Quit},
		{k.Read, k.Files, k.Find},
	}
}
