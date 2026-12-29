// Package tui is loremd's terminal app (ADR 0017). It reads the wiki through
// internal/wiki and internal/ops. What changes the wiki takes its lock.
package tui

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"charm.land/bubbles/v2/help"
	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/table"
	"charm.land/bubbles/v2/tree"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"
	"github.com/linaking/loremd/v2/internal/wiki"
)

const (
	// wide is the width from which the three panes sit side by side.
	wide       = 110
	treeWidth  = 28
	proofWidth = 40
	// rawContext is how many raw lines show either side of the cited one.
	rawContext = 2
)

const (
	focusPage = iota
	focusTree
	focusProof
)

// The 16 ANSI colors only, like the commands (ADR 0003).
var (
	bold   = lipgloss.NewStyle().Bold(true)
	faint  = lipgloss.NewStyle().Faint(true)
	title  = bold.Foreground(lipgloss.Blue)
	active = lipgloss.NewStyle().Reverse(true).Padding(0, 1)
	cursor = lipgloss.NewStyle().Foreground(lipgloss.Cyan)
)

// Marks on a source's summary page in the tree.
const (
	proposedMark = "◇"
	pendingMark  = "●"
	failedMark   = "✗"
)

type keys struct {
	Up, Down, Left, Right, PageUp, PageDown, NextLink, PrevLink, Follow, Back, Forward,
	Tree, Proof, Page, Outline, Backlinks, Order, Open, Help, Quit,
	Read, Files, Sources, Find, Filter, Diff, Copy,
	PullDue, PullOne, Remove, Add, Edit, Rename key.Binding
}

func bind(help, desc string, ks ...string) key.Binding {
	return key.NewBinding(key.WithKeys(ks...), key.WithHelp(help, desc))
}

var keymap = keys{
	Up:        bind("↑/k", "previous claim", "up", "k"),
	Down:      bind("↓/j", "next claim", "down", "j"),
	Left:      bind("←/h", "scroll left/fold", "left", "h"),
	Right:     bind("→/l", "scroll right/unfold", "right", "l"),
	PageUp:    bind("pgup", "page up", "pgup", "b"),
	PageDown:  bind("pgdn", "page down", "pgdown", "space"),
	NextLink:  bind("tab", "next link", "tab"),
	PrevLink:  bind("shift+tab", "previous link", "shift+tab"),
	Follow:    bind("⏎", "follow", "enter"),
	Back:      bind("[", "back", "["),
	Forward:   bind("]", "forward", "]"),
	Tree:      bind("t", "pages", "t"),
	Proof:     bind("p", "proof", "p"),
	Page:      bind("esc", "to page", "esc"),
	Outline:   bind("o", "outline", "o"),
	Backlinks: bind("B", "backlinks", "B"),
	Order:     bind("H", "tree by kind/parent", "H"),
	Open:      bind("ctrl+o", "open outside", "ctrl+o"),
	Help:      bind("?", "all keys", "?"),
	Quit:      bind("q", "quit", "q", "ctrl+c"),
	Read:      bind("1", "Read screen", "1"),
	Files:     bind("2", "Files screen", "2"),
	Sources:   bind("3", "Sources screen", "3"),
	PullDue:   bind("P", "pull due", "P"),
	PullOne:   bind("p", "pull this one", "p"),
	Remove:    bind("x", "remove", "x"),
	Add:       bind("a", "add a source", "a"),
	Edit:      bind("e", "edit source", "e"),
	Rename:    bind("r", "rename", "r"),
	Find:      bind("ctrl+k", "find anything", "ctrl+k"),
	Filter:    bind("/", "filter files", "/"),
	Diff:      bind("v", "diff or content", "v"),
	Copy:      bind("y", "copy path", "y"),
}

func (k keys) ShortHelp() []key.Binding {
	return []key.Binding{k.Up, k.Down, k.NextLink, k.Follow, k.Tree, k.Proof, k.Find, k.Help, k.Quit}
}

func (k keys) FullHelp() [][]key.Binding {
	return [][]key.Binding{
		{k.Up, k.Down, k.PageUp, k.PageDown, k.Left},
		{k.Right, k.NextLink, k.PrevLink, k.Follow, k.Back},
		{k.Forward, k.Outline, k.Backlinks, k.Open, k.Order},
		{k.Tree, k.Proof, k.Page, k.Help, k.Quit},
		{k.Read, k.Files, k.Sources, k.Find, k.Rename},
	}
}

// overlay is a list to pick from over the page: the outline or the backlinks.
type overlay struct {
	title string
	items []string
	at    int
	pick  func(int)
}

// place is a page and the claim the reader was on, for back and forward.
type place struct {
	name  string
	claim int
}

type model struct {
	w        *wiki.Wiki
	name     string // the wiki's
	pages    []wiki.Page
	sources  []*wiki.Source
	pending  map[string]bool
	byParent bool

	width, height int
	focus         int
	tree          tree.Model
	view          viewport.Model // the page
	proof         viewport.Model
	help          help.Model
	status        string
	over          *overlay

	page      *wiki.Page // nil before one is opened
	lines     []string
	bodyStart int
	claims    []wiki.Claim
	doc       rendered
	claim     int
	link      int // the selected one, -1 for none
	x         int // how far wide lines are scrolled sideways

	back, forward []place
	screen        int
	files         *files  // nil until the Files screen is first opened
	finder        *finder // nil unless finding

	table            table.Model
	pendingFiles     map[string][]string // each source's, with how each stands
	failures         map[string]string   // why each source failed in the last pull
	detail, scroll   int                 // how far the details and a question are scrolled
	ask              *prompt             // nil unless asking
	job              *job                // nil unless pulling
	locked, quitting bool
	cmds             Commands
	start            Start   // done on the first size, then zero
	form             *form   // nil unless a form is up
	adding           *adding // nil unless a source is being added
	// open opens a URL or file in the desktop's app for it.
	open func(string) error
}

// Run shows the app until the person quits. name is what the wiki is called.
func Run(w *wiki.Wiki, name string, cmds Commands, start Start) error {
	m, err := newModel(w, name)
	if err != nil {
		return err
	}
	m.cmds, m.start = cmds, start
	var options []tea.ProgramOption
	// Any NO_COLOR value counts (no-color.org).
	if os.Getenv("NO_COLOR") != "" {
		options = append(options, tea.WithColorProfile(colorprofile.ASCII))
	}
	_, err = tea.NewProgram(m, options...).Run()
	// A question left unanswered holds the lock.
	if m.job == nil {
		m.discard()
	}
	return err
}

func newModel(w *wiki.Wiki, name string) (*model, error) {
	m := &model{w: w, name: oneLine(name), focus: focusTree, link: -1, help: help.New(), view: viewport.New(), proof: viewport.New(), open: openOutside, table: newTable()}
	var err error
	if m.pages, err = w.Pages(); err != nil {
		return nil, err
	}
	if m.sources, err = w.Sources(); err != nil {
		return nil, err
	}
	// A broken source is for lint to report; the pages still read.
	if m.pending, err = w.PendingNames(m.sources); err != nil {
		m.status = oneLine(err.Error())
	}
	m.view.KeyMap = viewport.KeyMap{}
	m.view.LeftGutterFunc = m.gutter
	m.proof.KeyMap = viewport.KeyMap{}
	m.proof.SoftWrap = true
	m.buildTree()
	return m, nil
}

func (m *model) Init() tea.Cmd { return nil }

func (m *model) narrow() bool { return m.width < wide }

func (m *model) source(name string) *wiki.Source {
	for _, s := range m.sources {
		if strings.EqualFold(s.Name, name) {
			return s
		}
	}
	return nil
}

func (m *model) find(name string) *wiki.Page {
	for i := range m.pages {
		if strings.EqualFold(m.pages[i].Name, name) {
			return &m.pages[i]
		}
	}
	return nil
}

// entry is a tree node's value: a page, or a kind's heading.
type entry struct {
	label, page string
}

func (e entry) String() string { return e.label }

func (m *model) label(p wiki.Page) string {
	var marks string
	s := m.source(p.Name)
	if p.Proposed || s != nil && s.Proposed {
		marks += proposedMark
	}
	if s != nil {
		if m.pending[s.Name] {
			marks += pendingMark
		}
		if m.w.PullFailed(s) {
			marks += failedMark
		}
	}
	if marks != "" {
		marks += " "
	}
	return marks + oneLine(p.Title)
}

// buildTree nests pages under their parents, either all together or within each kind.
func (m *model) buildTree() {
	seen := map[string]bool{}
	var node func(p wiki.Page, sameKind bool) *tree.Node
	node = func(p wiki.Page, sameKind bool) *tree.Node {
		seen[p.Name] = true
		n := tree.Root(entry{m.label(p), p.Name})
		for _, c := range m.pages {
			if !seen[c.Name] && strings.EqualFold(c.Parent, p.Name) && (!sameKind || c.Kind == p.Kind) {
				n.Child(node(c, sameKind))
			}
		}
		return n
	}
	// add puts the pages of one group under root: first those with no parent in
	// the group, then any left, which only a loop of parents leaves.
	add := func(root *tree.Node, group []wiki.Page, sameKind bool) {
		for _, p := range group {
			parent := m.find(p.Parent)
			if !seen[p.Name] && (parent == nil || sameKind && parent.Kind != p.Kind) {
				root.Child(node(p, sameKind))
			}
		}
		for _, p := range group {
			if !seen[p.Name] {
				root.Child(node(p, sameKind))
			}
		}
	}

	root := tree.Root(entry{label: m.name})
	if m.byParent {
		add(root, m.pages, false)
	} else {
		var kinds []string
		for _, k := range m.w.Config.PageKinds {
			kinds = append(kinds, k.Name)
		}
		var unknown []string
		for _, p := range m.pages {
			if !slices.Contains(kinds, p.Kind) && !slices.Contains(unknown, p.Kind) {
				unknown = append(unknown, p.Kind)
			}
		}
		slices.Sort(unknown)
		for _, k := range append(kinds, unknown...) {
			var group []wiki.Page
			for _, p := range m.pages {
				if p.Kind == k {
					group = append(group, p)
				}
			}
			if len(group) == 0 {
				continue
			}
			if k == "" {
				k = "(no page kind)"
			}
			n := tree.Root(entry{label: oneLine(k)})
			add(n, group, true)
			root.Child(n)
		}
	}
	m.tree = newTree(root, treeWidth, max(m.bodyHeight(), 1))
	if m.page != nil {
		m.reveal(m.page.Name)
	}
}

// newTree styles a tree the way the app's trees look.
func newTree(root *tree.Node, width, height int) tree.Model {
	t := tree.New(root, width, height)
	t.SetShowHelp(false)
	styles := tree.DefaultDarkStyles()
	styles.RootNodeStyle = bold
	styles.ParentNodeStyle = lipgloss.NewStyle()
	styles.NodeStyle = lipgloss.NewStyle()
	styles.SelectedNodeStyle = lipgloss.NewStyle().Reverse(true)
	styles.EnumeratorStyle = faint.PaddingRight(1)
	styles.IndenterStyle = faint.PaddingRight(1)
	styles.CursorStyle = cursor.PaddingRight(1)
	styles.OpenIndicatorStyle = faint.PaddingRight(1)
	t.SetStyles(styles)
	return t
}

// reveal puts the tree's cursor on a page.
func (m *model) reveal(name string) {
	for _, n := range m.tree.AllNodes() {
		if e, ok := n.GivenValue().(entry); ok && e.page == name {
			m.tree.SetYOffset(n.YOffset())
			return
		}
	}
}

// show opens a page at a claim, leaving history alone.
func (m *model) show(name string, claim int) bool {
	p := m.find(name)
	if p == nil {
		m.status = "no page named " + oneLine(name)
		return false
	}
	lines, bodyStart, claims, err := m.w.ReadPage(*p, m.sources)
	if err != nil {
		m.status = oneLine(err.Error())
		return false
	}
	m.page, m.lines, m.bodyStart, m.claims = p, lines, bodyStart, claims
	m.claim, m.link, m.x = min(claim, max(len(claims)-1, 0)), -1, 0
	m.over = nil
	m.reveal(p.Name)
	m.view.SetYOffset(0)
	m.layout()
	if claim > 0 {
		m.scrollToClaim()
	}
	return true
}

// visit is show from a link or the tree, which back can undo.
func (m *model) visit(name string) {
	var from *place
	if m.page != nil {
		from = &place{m.page.Name, m.claim}
	}
	if !m.show(name, 0) {
		return
	}
	m.focus = focusPage
	if from != nil && from.name != m.page.Name {
		m.back, m.forward = append(m.back, *from), nil
	}
}

// step goes back or forward: from is the history walked, to the one walked into.
func (m *model) step(from, to *[]place) {
	if len(*from) == 0 {
		return
	}
	last := (*from)[len(*from)-1]
	here := place{m.page.Name, m.claim}
	if m.show(last.name, last.claim) {
		*from = (*from)[:len(*from)-1]
		*to = append(*to, here)
		m.focus = focusPage
	}
}

func (m *model) footer() string {
	m.help.SetWidth(m.width)
	if m.form != nil {
		return m.help.ShortHelpView([]key.Binding{bind("⏎", "next", "enter"), bind("shift+tab", "back", "shift+tab"),
			bind("pgdn", "scroll preview", "pgdown"), bind("esc", "cancel", "esc")})
	}
	switch m.screen {
	case screenFiles:
		return m.help.View(filesKeys{})
	case screenSources:
		return m.help.View(sourcesKeys{})
	}
	return m.help.View(keymap)
}

// bodyHeight is what's left between the header and the status line and footer.
func (m *model) bodyHeight() int {
	return max(m.height-2-lipgloss.Height(m.footer()), 1)
}

// header is the page's frontmatter on one line.
func (m *model) header() string {
	p := m.page
	parts := []string{p.Kind}
	if p.Parent != "" {
		parts = append(parts, "parent: "+p.Parent)
	}
	if s := m.source(p.Name); p.Proposed || s != nil && s.Proposed {
		parts = append(parts, "proposed")
	}
	if p.Description != "" {
		parts = append(parts, p.Description)
	}
	return faint.Render(oneLine(strings.Join(parts, " · ")))
}

func (m *model) pageWidth() int {
	if m.narrow() {
		return m.width
	}
	return m.width - treeWidth - proofWidth - 2
}

// layout sizes the panes and renders the page for them.
func (m *model) layout() {
	if m.width == 0 {
		return
	}
	h := m.bodyHeight()
	treeW, proofW, pageH := treeWidth, proofWidth, h-1 // under the header
	if m.narrow() {
		treeW, proofW, pageH = m.width, m.width, h-2 // and over the proof line
	}
	m.tree.SetSize(treeW, h)
	m.proof.SetWidth(proofW)
	m.proof.SetHeight(h)
	m.view.SetWidth(m.pageWidth())
	m.view.SetHeight(max(pageH, 1))
	m.layoutFiles()
	m.layoutSources()
	m.layoutForm()
	if m.page == nil {
		return
	}
	// 2 for the gutter.
	doc, err := render(m.lines, m.bodyStart, m.claims, max(m.pageWidth()-2, 10))
	if err != nil {
		m.status = oneLine(err.Error())
		return
	}
	m.doc = doc
	m.setContent()
	m.setProof()
}

// setContent gives the page pane its lines. Only those wider than it, such as a
// wide table's, move sideways, so the text around them stays in view.
func (m *model) setContent() {
	width := max(m.view.Width()-2, 1) // the gutter
	lines := m.doc.show(m.link)
	widest := 0
	for _, l := range lines {
		widest = max(widest, ansi.StringWidth(l))
	}
	m.x = min(max(m.x, 0), max(widest-width, 0))
	for i, l := range lines {
		if ansi.StringWidth(l) > width {
			lines[i] = ansi.Cut(l, m.x, m.x+width)
		}
	}
	m.view.SetContentLines(lines)
}

func (m *model) scrollSideways(by int) {
	m.x += by
	m.setContent()
}

// gutter bars the current claim's lines.
func (m *model) gutter(g viewport.GutterContext) string {
	if m.claim < len(m.doc.claims) {
		from := m.doc.claims[m.claim]
		if from >= 0 && g.Index >= from && g.Index < m.claimEnd(from) && !g.Soft {
			return cursor.Render("▌") + " "
		}
	}
	return "  "
}

// claimEnd is the line after the claim that starts at from: a blank one, or the next claim.
func (m *model) claimEnd(from int) int {
	for i := from + 1; i < len(m.doc.lines); i++ {
		if strings.TrimSpace(ansi.Strip(markRE.ReplaceAllString(m.doc.lines[i], ""))) == "" || slices.Contains(m.doc.claims, i) {
			return i
		}
	}
	return len(m.doc.lines)
}

func (m *model) scrollTo(line int) {
	if top := m.view.YOffset(); line < top || line >= top+m.view.Height()-1 {
		m.view.SetYOffset(max(line-2, 0))
	}
}

func (m *model) scrollToClaim() {
	if m.claim < len(m.doc.claims) && m.doc.claims[m.claim] >= 0 {
		m.scrollTo(m.doc.claims[m.claim])
	}
}

// move goes to the next or previous claim, or past the first or last one just scrolls.
func (m *model) move(by int) {
	next := m.claim + by
	if next < 0 || next >= len(m.claims) {
		m.view.SetYOffset(m.view.YOffset() + by)
		return
	}
	m.claim = next
	m.scrollToClaim()
	m.setProof()
}

// cites is what a citation shows in the proof pane.
func (m *model) cite(b *strings.Builder, c wiki.Cite) {
	line := func(format string, args ...any) { fmt.Fprintf(b, format+"\n", args...) }
	switch {
	case c.Who != "":
		line("%s", bold.Render("Stated by "+oneLine(c.Who)))
		line("on %s", c.Date)
		if _, after, ok := strings.Cut(c.Text, c.Date+" "); ok {
			line("%s", oneLine(after))
		}
	case c.Source != nil:
		s := c.Source
		state := "shipped"
		if s.Proposed {
			state = "proposed"
		}
		line("%s", bold.Render(oneLine(m.title(s.Name))))
		kind, interval, pulled := s.SourceKind, s.Interval, s.Pulled
		if s.Adopted() {
			kind, interval, pulled = "dropped file", "-", "-"
		} else if pulled == "" {
			pulled = "never"
		}
		line("%s · %s", state, oneLine(kind))
		line("interval %s · pulled %s", oneLine(interval), oneLine(pulled))
		if c.Raw == "" {
			line("%s", faint.Render("cites no raw line"))
			return
		}
		line("%s", faint.Render(fmt.Sprintf("%s:%d", oneLine(c.Raw), c.Line)))
		raw, err := m.w.RawLines(s, c.Raw)
		switch {
		case errors.Is(err, os.ErrNotExist):
			line("%s", "the raw file is gone")
		case err != nil:
			line("%s", oneLine(err.Error()))
		case c.Line < 1 || c.Line > len(raw):
			line("the raw file has %d line(s)", len(raw))
		default:
			for i := max(c.Line-rawContext, 1); i <= min(c.Line+rawContext, len(raw)); i++ {
				if i == c.Line {
					line("%s %s", cursor.Render("▸"), clean(raw[i-1]))
				} else {
					line("%s", faint.Render("  "+clean(raw[i-1])))
				}
			}
		}
	default:
		// Not a citation's shape, or its summary page is missing: show it as it is.
		line("%s", oneLine(c.Text))
	}
}

func (m *model) title(name string) string {
	if p := m.find(name); p != nil {
		return p.Title
	}
	return name
}

// counts are the page's claims by the evidence behind them. One claim can be
// both cited and proposed.
func (m *model) counts() (cited, proposed, uncited, stated int) {
	for _, c := range m.claims {
		isCited, isStated, isProposed := false, false, c.Proposed
		for _, x := range c.Cites {
			if x.Source != nil {
				isCited = true
				isProposed = isProposed || x.Source.Proposed
			}
			isStated = isStated || x.Who != ""
		}
		if isCited {
			cited++
		}
		if isStated {
			stated++
		}
		if isProposed {
			proposed++
		}
		if len(c.Cites) == 0 {
			uncited++
		}
	}
	return
}

func (m *model) setProof() {
	var b strings.Builder
	b.WriteString(title.Render("Proof") + "\n")
	switch {
	case m.claim >= len(m.claims):
		b.WriteString("no claims on this page\n")
	case len(m.claims[m.claim].Cites) == 0:
		b.WriteString("no citation\n")
	default:
		for i, c := range m.claims[m.claim].Cites {
			if i > 0 {
				b.WriteString("\n")
			}
			m.cite(&b, c)
		}
	}
	cited, proposed, uncited, stated := m.counts()
	fmt.Fprintf(&b, "\n%s", faint.Render(fmt.Sprintf("%d cited · %d proposed\n%d uncited · %d stated", cited, proposed, uncited, stated)))
	m.proof.SetContent(b.String())
	m.proof.SetYOffset(0)
}

// proofLine is the proof under a narrow page.
func (m *model) proofLine() string {
	if m.claim >= len(m.claims) {
		return "no claims"
	}
	cites := m.claims[m.claim].Cites
	if len(cites) == 0 {
		return "no citation"
	}
	c := cites[0]
	var s string
	switch {
	case c.Who != "":
		s = "stated by " + c.Who + ", " + c.Date
	case c.Source != nil:
		s = m.title(c.Source.Name)
		if c.Source.Proposed {
			s += " · proposed"
		}
		if c.Raw != "" {
			s += fmt.Sprintf(" · %s:%d", c.Raw, c.Line)
		}
	default:
		s = c.Text
	}
	if len(cites) > 1 {
		s = fmt.Sprintf("(+%d) %s", len(cites)-1, s)
	}
	return oneLine(s)
}

func (m *model) selectLink(by int) {
	n := len(m.doc.links)
	if n == 0 {
		m.status = "no links on this page"
		return
	}
	switch {
	case m.link >= 0:
		m.link = (m.link + by + n) % n
	default:
		// Start from what's on screen.
		m.link = max(slices.IndexFunc(m.doc.links, func(l pageLink) bool { return l.line >= m.view.YOffset() }), 0)
		if by < 0 {
			m.link = (m.link - 1 + n) % n
		}
	}
	m.setContent()
	l := m.doc.links[m.link]
	m.scrollTo(l.line)
	m.status = fmt.Sprintf("link %d/%d → %s", m.link+1, n, describe(l.dest))
}

func (m *model) follow() {
	if m.link < 0 || m.link >= len(m.doc.links) {
		return
	}
	dest := m.doc.links[m.link].dest
	if name := wiki.LinkTarget(dest); name != "" {
		// A link is written from pages/, and names are unique, so the last part does.
		m.visit(path.Base(name))
		return
	}
	m.openDest(dest)
}

// openDest opens a web link, or an image in the wiki, outside. Anything else a
// page might name, such as a script on disk, is left alone.
func (m *model) openDest(dest string) {
	target := dest
	if !webLink(dest) {
		file, _, _ := strings.Cut(strings.Trim(dest, "<>"), "#")
		rel := path.Join(wiki.PagesDir, file)
		if !imageExts[strings.ToLower(path.Ext(file))] || !filepath.IsLocal(filepath.FromSlash(rel)) {
			m.status = "can't open " + oneLine(dest)
			return
		}
		target = m.inWiki(rel)
		if target == "" {
			m.status = "no file in the wiki at " + oneLine(dest)
			return
		}
	}
	m.opened(target)
}

// inWiki is the full path of a regular file at rel that's really inside the wiki, or "".
func (m *model) inWiki(rel string) string {
	root, err := os.OpenRoot(m.w.Root)
	if err != nil {
		return ""
	}
	defer root.Close()
	if info, err := root.Stat(filepath.FromSlash(rel)); err != nil || !info.Mode().IsRegular() {
		return ""
	}
	return filepath.Join(m.w.Root, filepath.FromSlash(rel))
}

func (m *model) opened(target string) {
	if err := m.open(target); err != nil {
		m.status = oneLine("couldn't open: " + err.Error())
		return
	}
	m.status = "opened " + oneLine(target)
}

func openOutside(target string) error {
	argv := []string{"xdg-open", target}
	if runtime.GOOS == "darwin" {
		argv[0] = "open"
	}
	cmd := exec.Command(argv[0], argv[1:]...)
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}

func (m *model) outline() {
	items := make([]string, len(m.doc.headings))
	for i, h := range m.doc.headings {
		items[i] = h.text
	}
	headings := m.doc.headings
	m.over = &overlay{title: "Outline", items: items, pick: func(i int) {
		m.over = nil
		m.view.SetYOffset(headings[i].line)
		// Go to the first claim under the heading.
		if c := slices.IndexFunc(m.doc.claims, func(line int) bool { return line >= headings[i].line }); c >= 0 {
			m.claim = c
			m.setProof()
		}
	}}
}

func (m *model) backlinks() {
	found, err := m.w.LinksTo(m.page.Name)
	if err != nil {
		m.status = oneLine(err.Error())
		return
	}
	var items, names []string
	for _, f := range found {
		name := strings.TrimSuffix(path.Base(f.Path), ".md")
		if !slices.Contains(names, name) {
			names = append(names, name)
			items = append(items, oneLine(m.title(name)))
		}
	}
	m.over = &overlay{title: "Backlinks", items: items, pick: func(i int) { m.visit(names[i]) }}
}

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.layout()
		m.scrollToClaim()
		start := m.start
		m.start = Start{}
		return m, m.begin(start)
	case tea.KeyPressMsg:
		// While a text field has focus, letters are text.
		if msg.String() == "ctrl+c" || key.Matches(msg, keymap.Quit) && !m.typing() {
			// A pull cut short would leave the wiki locked and half written.
			// A second ctrl+c quits anyway.
			if m.job != nil && !(m.quitting && msg.String() == "ctrl+c") {
				m.quitting = true
				return m, nil
			}
			m.ask = nil
			if m.job == nil {
				m.discard()
			}
			return m, tea.Quit
		}
		m.status = ""
		return m, m.press(msg)
	case tea.PasteMsg:
		return m, m.paste(msg)
	case pullStarted:
		m.job.name = msg.name
		m.job.n++
		return m, m.job.listen()
	case pullDone:
		return m, m.pulled(msg)
	case previewed:
		return m, m.previewed(msg)
	case sourceAdded:
		return m, m.added(msg)
	case CancelForm:
		m.cancelForm(msg.Err)
	case AgentDone:
		m.agentDone(msg)
	case spinner.TickMsg:
		if m.job != nil {
			var cmd tea.Cmd
			m.job.spinner, cmd = m.job.spinner.Update(msg)
			return m, cmd
		}
	default:
		// A form's own messages, such as moving to its next field.
		if m.form != nil {
			return m, m.updateForm(msg)
		}
	}
	return m, nil
}

func (m *model) typing() bool {
	return m.form != nil || m.finder != nil || m.screen == screenFiles && m.files.filter.Focused()
}

func (m *model) press(msg tea.KeyPressMsg) tea.Cmd {
	is := func(b key.Binding) bool { return key.Matches(msg, b) }
	switch {
	case m.ask != nil:
		return m.pressPrompt(msg)
	case m.form != nil:
		return m.pressForm(msg)
	case m.finder != nil:
		return m.pressFinder(msg)
	case is(keymap.Find):
		return m.openFinder()
	case m.screen == screenFiles && m.files.filter.Focused():
		return m.pressFilter(msg)
	case is(keymap.Read):
		m.switchTo(screenRead)
		return nil
	case is(keymap.Files):
		m.switchTo(screenFiles)
		return nil
	case is(keymap.Sources):
		m.switchTo(screenSources)
		return nil
	case is(keymap.Help):
		m.help.ShowAll = !m.help.ShowAll
		m.layout()
		if m.help.ShowAll {
			m.status = fmt.Sprintf("%s proposed · %s pending · %s last pull failed", proposedMark, pendingMark, failedMark)
		}
		return nil
	case m.screen == screenFiles:
		return m.pressFiles(msg)
	case m.screen == screenSources:
		return m.pressSources(msg)
	}
	if is(keymap.Rename) && m.over == nil && m.page != nil && m.focus != focusTree {
		return m.rename(m.page.Name)
	}
	m.pressRead(msg)
	return nil
}

func (m *model) pressRead(msg tea.KeyPressMsg) {
	is := func(b key.Binding) bool { return key.Matches(msg, b) }
	if o := m.over; o != nil {
		switch {
		case is(keymap.Up):
			o.at = max(o.at-1, 0)
		case is(keymap.Down):
			o.at = min(o.at+1, max(len(o.items)-1, 0))
		case is(keymap.Follow) && len(o.items) > 0:
			o.pick(o.at)
		case is(keymap.Page), is(keymap.Outline), is(keymap.Backlinks):
			m.over = nil
		}
		return
	}
	switch {
	case is(keymap.Page):
		if m.page != nil {
			m.focus = focusPage
		}
	case is(keymap.Tree):
		m.toggle(focusTree)
	case is(keymap.Proof):
		m.toggle(focusProof)
	case is(keymap.Order):
		m.byParent = !m.byParent
		m.buildTree()
		m.layout()
	case m.focus == focusTree:
		m.pressTree(msg)
	case m.page == nil:
	case is(keymap.Back):
		m.step(&m.back, &m.forward)
	case is(keymap.Forward):
		m.step(&m.forward, &m.back)
	case is(keymap.Outline):
		m.outline()
	case is(keymap.Backlinks):
		m.backlinks()
	case m.focus == focusProof:
		switch {
		case is(keymap.Up):
			m.proof.ScrollUp(1)
		case is(keymap.Down):
			m.proof.ScrollDown(1)
		case is(keymap.PageUp):
			m.proof.PageUp()
		case is(keymap.PageDown):
			m.proof.PageDown()
		}
	case is(keymap.Up):
		m.move(-1)
	case is(keymap.Down):
		m.move(1)
	case is(keymap.Left):
		m.scrollSideways(-8)
	case is(keymap.Right):
		m.scrollSideways(8)
	case is(keymap.PageUp):
		m.view.PageUp()
	case is(keymap.PageDown):
		m.view.PageDown()
	case is(keymap.NextLink):
		m.selectLink(1)
	case is(keymap.PrevLink):
		m.selectLink(-1)
	case is(keymap.Follow):
		m.follow()
	case is(keymap.Open):
		// The selected web link or image, else the page's file, for what only
		// another app can show, such as a diagram.
		if m.link >= 0 && m.link < len(m.doc.links) && wiki.LinkTarget(m.doc.links[m.link].dest) == "" {
			m.openDest(m.doc.links[m.link].dest)
		} else if file := m.inWiki(m.page.Path); file != "" {
			m.opened(file)
		}
	}
}

// toggle moves the focus to a side pane, or back to the page.
func (m *model) toggle(pane int) {
	if m.focus == pane && m.page != nil {
		m.focus = focusPage
	} else {
		m.focus = pane
	}
}

func (m *model) pressTree(msg tea.KeyPressMsg) {
	is := func(b key.Binding) bool { return key.Matches(msg, b) }
	switch {
	case is(keymap.Up):
		m.tree.Up()
	case is(keymap.Down):
		m.tree.Down()
	case is(keymap.PageUp):
		m.tree.PageUp()
	case is(keymap.PageDown):
		m.tree.PageDown()
	case is(keymap.Left):
		m.tree.CloseCurrentNode()
	case is(keymap.Right):
		m.tree.OpenCurrentNode()
	case is(keymap.Follow):
		n := m.tree.NodeAtCurrentOffset()
		if n == nil {
			return
		}
		if e, ok := n.GivenValue().(entry); ok && e.page != "" {
			m.visit(e.page)
		} else {
			m.tree.ToggleCurrentNode()
		}
	}
}

// pane fits s into exactly width by height.
func pane(s string, width, height int) string {
	lines := strings.Split(s, "\n")
	out := make([]string, height)
	for i := range out {
		if i < len(lines) {
			out[i] = ansi.Truncate(lines[i], width, "…")
		}
		out[i] += strings.Repeat(" ", max(width-ansi.StringWidth(out[i]), 0))
	}
	return strings.Join(out, "\n")
}

func (m *model) overlayView(height int) string {
	o := m.over
	lines := []string{title.Render(o.title)}
	if len(o.items) == 0 {
		lines = append(lines, "none")
	}
	// Keep the chosen item on screen.
	for i := max(o.at-height+2, 0); i < len(o.items); i++ {
		if i == o.at {
			lines = append(lines, cursor.Render("→ ")+o.items[i])
		} else {
			lines = append(lines, "  "+o.items[i])
		}
	}
	return strings.Join(lines, "\n")
}

func (m *model) pageView(width, height int) string {
	switch {
	case m.over != nil:
		return pane(m.overlayView(height), width, height)
	case m.page == nil:
		return pane("Pick a page and press ⏎.", width, height)
	}
	body := m.header() + "\n" + m.view.View()
	if m.narrow() {
		return pane(body, width, height-1) + "\n" + pane(faint.Render("▸ "+m.proofLine()), width, 1)
	}
	return pane(body, width, height)
}

func (m *model) content() string {
	if m.width == 0 {
		return ""
	}
	h := m.bodyHeight()
	var header string
	for i, name := range []string{"1 Read", "2 Files", "3 Sources"} {
		if i == m.screen {
			header += active.Render(name)
		} else {
			header += faint.Render(" " + name + " ")
		}
	}
	header += "  " + bold.Render(m.name)
	var body string
	switch {
	case m.ask != nil:
		body = m.promptView(h)
	case m.form != nil || m.adding != nil:
		body = m.formView(h)
	case m.screen == screenSources && m.finder == nil:
		body = m.sourcesView(h)
	case m.finder != nil:
		body = m.finderView(h)
	case m.screen == screenFiles:
		body = m.filesView(h)
	case !m.narrow():
		sep := faint.Render(strings.TrimSuffix(strings.Repeat("│\n", h), "\n"))
		body = lipgloss.JoinHorizontal(lipgloss.Top, pane(m.tree.View(), treeWidth, h), sep,
			m.pageView(m.pageWidth(), h), sep, pane(m.proof.View(), proofWidth, h))
	case m.over == nil && m.focus == focusTree:
		body = pane(m.tree.View(), m.width, h)
	case m.over == nil && m.focus == focusProof:
		body = pane(m.proof.View(), m.width, h)
	default:
		body = m.pageView(m.width, h)
	}
	status := m.status
	if m.job != nil && status == "" {
		status = m.jobLine()
	}
	return strings.Join([]string{pane(header, m.width, 1), body, pane(status, m.width, 1), m.footer()}, "\n")
}

func (m *model) View() tea.View {
	v := tea.NewView(m.content())
	v.AltScreen = true
	v.WindowTitle = "loremd · " + m.name
	return v
}
