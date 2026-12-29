package cli

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"charm.land/bubbles/v2/tree"
	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	"github.com/linaking/loremd/v2/internal/connector"
)

// targetField is add's target prompt. Left empty for a file or git source, it opens
// a picker. It stays one field of add's form, so the person can still go back.
type targetField struct {
	*huh.Input
	kind, target *string
	err          error               // why the picker couldn't run
	abort        func(error) tea.Cmd // gives up the whole form
}

func (f *targetField) browses() bool { return *f.kind == "file" || *f.kind == "git" }

func (f *targetField) Update(msg tea.Msg) (huh.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		if k := msg.String(); (k == "enter" || k == "tab") && *f.target == "" && f.browses() {
			p := &picking{kind: *f.kind}
			return f, tea.Exec(p, func(err error) tea.Msg {
				p.err = err
				return p
			})
		}
	case *picking:
		if msg.handled { // huh passes a message to the focused field twice
			return f, nil
		}
		msg.handled = true
		switch {
		case msg.err != nil:
			f.err = msg.err
			return f, f.abort(msg.err)
		case msg.aborted:
			return f, f.abort(nil)
		case msg.target != "":
			*f.target = msg.target
			f.Input.Value(f.target)
			return f, huh.NextField
		}
		return f, nil
	}
	_, cmd := f.Input.Update(msg)
	return f, cmd
}

// Huh's With methods return the field to use, which must stay this one.
func (f *targetField) WithTheme(t huh.Theme) huh.Field    { f.Input.WithTheme(t); return f }
func (f *targetField) WithKeyMap(k *huh.KeyMap) huh.Field { f.Input.WithKeyMap(k); return f }
func (f *targetField) WithWidth(w int) huh.Field          { f.Input.WithWidth(w); return f }
func (f *targetField) WithHeight(h int) huh.Field         { f.Input.WithHeight(h); return f }
func (f *targetField) WithPosition(p huh.FieldPosition) huh.Field {
	f.Input.WithPosition(p)
	return f
}

// picking runs the pickers for one target, while add's form is suspended.
type picking struct {
	kind, target     string
	aborted, handled bool
	err              error
	in               io.Reader
	out              io.Writer
}

func (p *picking) SetStdin(r io.Reader)  { p.in = r }
func (p *picking) SetStdout(w io.Writer) { p.out = w }
func (p *picking) SetStderr(io.Writer)   {}

// Run leaves target empty when the person goes back to the prompt.
func (p *picking) Run() error {
	start, err := os.Getwd()
	if err != nil {
		return err
	}
	if p.kind == "file" {
		return p.browse(&browser{title: "Pick files and folders", dir: start, accept: func(paths []string) (err error) {
			p.target, err = connector.FileTarget(paths)
			return err
		}})
	}

	var top string
	var files []string
	err = p.browse(&browser{title: "Pick a git checkout", dir: start, single: true, dirsOnly: true, accept: func(paths []string) (err error) {
		top, files, err = connector.CheckoutFiles(paths[0])
		return err
	}})
	if err != nil || top == "" || p.aborted {
		return err
	}
	// The files git doesn't ignore, and the folders that hold them.
	keep := map[string]bool{}
	for _, f := range files {
		full := filepath.Join(top, filepath.FromSlash(f))
		if info, err := os.Lstat(full); err != nil || !info.Mode().IsRegular() {
			continue
		}
		for ; full != top && !keep[full]; full = filepath.Dir(full) {
			keep[full] = true
		}
	}
	return p.browse(&browser{title: "Pick paths in " + visible(top), dir: top, top: top, keep: keep, accept: func(paths []string) (err error) {
		rels := make([]string, len(paths))
		for i, path := range paths {
			rel, err := filepath.Rel(top, path)
			if err != nil {
				return err
			}
			if rel != "." { // the top is ""
				rels[i] = filepath.ToSlash(rel)
			}
		}
		p.target, err = connector.CheckoutTarget(top, rels)
		return err
	}})
}

func (p *picking) browse(b *browser) error {
	b.marked = map[string]bool{}
	b.load()
	_, err := tea.NewProgram(b, tea.WithInput(p.in), tea.WithOutput(p.out)).Run()
	p.aborted = b.aborted
	return err
}

// browser is a tree of a folder to pick from, with marking.
type browser struct {
	title, dir string
	top        string          // the folder it can't go above, if any
	keep       map[string]bool // the only paths to list, if set
	single     bool            // pick the one under the cursor
	dirsOnly   bool
	accept     func(paths []string) error // its error keeps the picker open

	tree          tree.Model
	entries       map[*tree.Node]*entry
	marked        map[string]bool
	width, height int
	problem       string
	aborted       bool
}

type entry struct {
	path        string
	dir, loaded bool
}

func (b *browser) label(e *entry) string {
	name := filepath.Base(e.path)
	if e.dir {
		name = strings.TrimSuffix(name, string(filepath.Separator)) + string(filepath.Separator)
	}
	switch {
	case b.single:
		return visible(name)
	case b.marked[e.path]:
		return "[x] " + visible(name)
	}
	return "[ ] " + visible(name)
}

// add puts e's node under parent. A file is a plain child: Root would give it a
// folder's open and closed marker.
func (b *browser) add(parent *tree.Node, e *entry) {
	if e.dir {
		n := tree.Root(b.label(e)).Close()
		parent.Child(n)
		b.entries[n] = e
		return
	}
	parent.Child(b.label(e))
	children := parent.ChildNodes()
	b.entries[children[len(children)-1]] = e
}

// load rebuilds the tree at b.dir.
func (b *browser) load() {
	b.entries = map[*tree.Node]*entry{}
	e := &entry{path: b.dir, dir: true}
	root := tree.Root(visible(b.dir))
	b.entries[root] = e
	b.fill(root)
	b.tree = tree.New(root, b.width, b.treeHeight())
	b.tree.SetShowHelp(false)
	b.tree.KeyMap.PageDown.SetKeys("pgdown", "f") // space marks
	b.tree.KeyMap.Toggle.SetEnabled(false)        // enter picks
}

// fill lists a folder's node the first time it opens.
func (b *browser) fill(n *tree.Node) {
	e := b.entries[n]
	if !e.dir || e.loaded {
		return
	}
	list, err := os.ReadDir(e.path)
	if err != nil {
		b.problem = err.Error()
		return
	}
	e.loaded = true
	n.Open() // a closed node hides each child as it's added
	// Folders first, as file pickers list them.
	slices.SortStableFunc(list, func(x, y os.DirEntry) int {
		switch {
		case x.IsDir() == y.IsDir():
			return 0
		case x.IsDir():
			return -1
		}
		return 1
	})
	for _, d := range list {
		path := filepath.Join(e.path, d.Name())
		// Symlinks are left out: a source skips them inside a folder.
		if d.Name() == ".git" || !d.IsDir() && (b.dirsOnly || !d.Type().IsRegular()) || b.keep != nil && !b.keep[path] {
			continue
		}
		b.add(n, &entry{path: path, dir: d.IsDir()})
	}
}

func (b *browser) treeHeight() int { return max(b.height-4, 1) }

func (b *browser) Init() tea.Cmd { return nil }

func (b *browser) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		b.width, b.height = msg.Width, msg.Height
		b.tree.SetSize(b.width, b.treeHeight())
		b.tree.SetYOffset(b.tree.YOffset())
	case tea.KeyPressMsg:
		b.problem = ""
		n := b.tree.NodeAtCurrentOffset()
		e := b.entries[n]
		switch msg.String() {
		case "ctrl+c":
			b.aborted = true
			return b, tea.Quit
		case "esc", "q":
			return b, tea.Quit
		case "enter":
			paths := []string{e.path}
			if len(b.marked) > 0 {
				paths = paths[:0]
				for p := range b.marked {
					paths = append(paths, p)
				}
				slices.Sort(paths)
			}
			if err := b.accept(paths); err != nil {
				b.problem = err.Error()
				return b, nil
			}
			return b, tea.Quit
		case "space":
			// The folder shown isn't marked: it's picked by entering with no marks.
			if !b.single && b.tree.YOffset() > 0 {
				if b.marked[e.path] {
					delete(b.marked, e.path)
				} else {
					b.marked[e.path] = true
				}
				n.SetValue(b.label(e))
				b.tree.SetYOffset(b.tree.YOffset()) // redraws
			}
			return b, nil
		case "backspace", "left", "h":
			if msg.String() == "backspace" || b.tree.YOffset() == 0 {
				b.up()
				return b, nil
			}
		case "right", "l":
			b.fill(n)
		}
		var cmd tea.Cmd
		b.tree, cmd = b.tree.Update(msg)
		return b, cmd
	}
	return b, nil
}

// up shows the parent folder, with the cursor on the one it came from.
func (b *browser) up() {
	from, parent := b.dir, filepath.Dir(b.dir)
	if from == b.top || parent == from {
		return
	}
	b.dir = parent
	b.load()
	for n, e := range b.entries {
		if e.path == from {
			b.tree.SetYOffset(n.YOffset())
		}
	}
}

func (b *browser) View() tea.View {
	keys := "↑/↓ move · →/← open/close · space mark · enter pick · esc back"
	if b.single {
		keys = "↑/↓ move · →/← open/close · enter pick · esc back"
	}
	if b.top == "" {
		keys += " · backspace up"
	}
	status := b.problem
	if status == "" && len(b.marked) > 0 {
		status = fmt.Sprintf("%d marked", len(b.marked))
	}
	v := tea.NewView(strings.Join([]string{b.title, b.tree.View(), status, keys}, "\n"))
	v.AltScreen = true
	return v
}
