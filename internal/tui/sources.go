package tui

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/table"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/linaking/loremd/v2/internal/connector"
	"github.com/linaking/loremd/v2/internal/ops"
	"github.com/linaking/loremd/v2/internal/wiki"
)

const barWidth = 20

// prompt is a yes or no question over the screen. Only y says yes.
type prompt struct {
	text    string
	yes, no func() tea.Cmd
}

// job is the pull that's running.
type job struct {
	name     string // the source being pulled
	n, total int
	events   chan tea.Msg
	spinner  spinner.Model
}

type pullStarted struct{ name string }

type pullFailure struct{ name, err string }

type pullDone struct {
	p       ops.Pulled
	failed  []pullFailure
	skipped []string // not approved
	err     error
}

// withLock runs then holding the writing lock, which then, or what it starts,
// must give up with unlock. A held lock is removed only if the person says so.
func (m *model) withLock(op string, then func() tea.Cmd) tea.Cmd {
	err := m.w.Lock(op)
	var locked *wiki.LockedError
	switch {
	case errors.As(err, &locked):
		held, what := locked.Lock, "The wiki is locked by "
		if held.Title != "" {
			what = "A session is open, and removing its lock abandons it. It's held by "
		}
		m.ask = &prompt{text: what + oneLine(held.String()) + ".\n\nRemove the lock?", yes: func() tea.Cmd {
			if _, err := m.w.BreakLockHeldBy(held); err != nil {
				m.status = oneLine(err.Error())
				return nil
			}
			return m.withLock(op, then)
		}}
		return nil
	case err != nil:
		m.status = oneLine(err.Error())
		return nil
	}
	m.locked = true
	return then()
}

func (m *model) unlock() {
	if !m.locked {
		return
	}
	m.locked = false
	if err := m.w.Unlock(); err != nil {
		m.status = oneLine(err.Error())
	}
}

// startPull pulls the source named, or with "" every one that's due. Every
// approval is asked for before anything is pulled.
func (m *model) startPull(name string) tea.Cmd {
	if m.job != nil {
		m.status = "a pull is running"
		return nil
	}
	return m.withLock("pull", func() tea.Cmd {
		now := time.Now()
		var done pullDone
		fail := func(s *wiki.Source, err error) {
			done.failed = append(done.failed, pullFailure{s.Name, err.Error()})
		}
		// Sources read afresh: the pull writes to them while the app shows its own.
		due, adopted, err := ops.Due(m.w, name, now, fail)
		if err != nil || adopted != nil || len(due) == 0 && len(done.failed) == 0 {
			m.unlock()
			switch {
			case err != nil:
				m.status = oneLine(err.Error())
			case adopted != nil:
				m.status = oneLine(adopted.Name + " has no connector, so there's nothing to pull")
			default:
				m.status = "nothing is due"
			}
			return nil
		}
		var ready []ops.Ready
		var next func(int) tea.Cmd
		next = func(i int) tea.Cmd {
			for ; i < len(due); i++ {
				s := due[i]
				c, err := connector.Get(s.SourceKind)
				if err != nil {
					fail(s, err)
					continue
				}
				approved, err := m.w.Approved(s)
				if err != nil {
					fail(s, err)
					continue
				}
				if approved {
					ready = append(ready, ops.Ready{Source: s, Connector: c})
					continue
				}
				a, ok := c.(connector.Approvable)
				if !ok {
					fail(s, fmt.Errorf("a %s source can't be approved", s.SourceKind))
					continue
				}
				text, err := a.ApprovalText(s.Target)
				if err != nil {
					fail(s, err)
					continue
				}
				m.ask = &prompt{
					text: approvalQuestion(s, text),
					yes: func() tea.Cmd {
						if err := m.w.Approve(s, time.Now()); err != nil {
							fail(s, err)
						} else {
							ready = append(ready, ops.Ready{Source: s, Connector: c})
						}
						return next(i + 1)
					},
					no: func() tea.Cmd {
						done.skipped = append(done.skipped, s.Name)
						return next(i + 1)
					},
				}
				return nil
			}
			return m.pull(ready, done, now)
		}
		return next(0)
	})
}

// pull runs the pull off the screen's loop, which hears of it over a channel.
func (m *model) pull(ready []ops.Ready, done pullDone, now time.Time) tea.Cmd {
	events := make(chan tea.Msg, len(ready)+1) // never blocks the pull
	m.job = &job{total: len(ready), events: events,
		spinner: spinner.New(spinner.WithStyle(cursor))}
	w := m.w
	go func() {
		p, err := ops.Pull(w, ready, connector.Delivery{}, now,
			func(s *wiki.Source) { events <- pullStarted{s.Name} },
			func(s *wiki.Source, err error) {
				done.failed = append(done.failed, pullFailure{s.Name, err.Error()})
			})
		done.p, done.err = p, err
		events <- done
	}()
	return tea.Batch(m.job.listen(), m.job.spinner.Tick)
}

func (j *job) listen() tea.Cmd { return func() tea.Msg { return <-j.events } }

func (m *model) pulled(done pullDone) tea.Cmd {
	m.job = nil
	m.unlock()
	m.reload()
	var parts []string
	m.failures = map[string]string{}
	if done.err != nil {
		parts = append(parts, done.err.Error())
	}
	if len(done.failed) > 0 {
		var names []string
		for _, f := range done.failed {
			names = append(names, f.name)
			m.failures[f.name] = f.err
		}
		parts = append(parts, "failed: "+strings.Join(names, ", "))
	}
	switch {
	case done.err != nil:
	case len(done.p.Names) > 0 && done.p.Committed:
		parts = append(parts, "pulled "+strings.Join(done.p.Names, ", "))
	case len(done.p.Names) > 0:
		parts = append(parts, "nothing new from "+strings.Join(done.p.Names, ", "))
	}
	if len(done.skipped) > 0 {
		parts = append(parts, "not approved: "+strings.Join(done.skipped, ", "))
	}
	agent := m.needsAgent(done.p.Waiting, &parts)
	m.status = oneLine(strings.Join(parts, " · "))
	m.showSource()
	if m.quitting {
		return tea.Quit
	}
	return agent
}

// jobLine is the status line while a pull runs.
func (m *model) jobLine() string {
	j := m.job
	// bubbles/progress would bring in a new module.
	done := max(j.n-1, 0) * barWidth / max(j.total, 1)
	bar := title.Render(strings.Repeat("█", done)) + faint.Render(strings.Repeat("░", barWidth-done))
	s := fmt.Sprintf("%s %s pulling %d/%d %s", j.spinner.View(), bar, j.n, j.total, oneLine(j.name))
	if j.total == 0 {
		s = j.spinner.View() + " " + oneLine(j.name)
	}
	if m.quitting {
		s += " · quitting when it's done"
	}
	return s
}

func (m *model) remove() tea.Cmd {
	s := m.selected()
	if s == nil {
		return nil
	}
	if m.job != nil {
		m.status = "a pull is running"
		return nil
	}
	name := s.Name
	return m.withLock("remove", func() tea.Cmd {
		done := func(err error) tea.Cmd {
			m.unlock()
			if err != nil {
				m.status = oneLine(err.Error())
			}
			return nil
		}
		srcs, err := m.w.Sources()
		if err != nil {
			return done(err)
		}
		s, err := ops.FindSource(srcs, name)
		if err != nil {
			return done(err)
		}
		links, err := m.w.LinksTo(s.Name)
		if err != nil {
			return done(err)
		}
		text := "Remove " + oneLine(s.Name) + " and " + oneLine(s.Raw) + "?"
		if len(links) > 0 {
			text += fmt.Sprintf("\n\n%d link(s) to it would break:", len(links))
			for _, l := range links {
				text += "\n  " + oneLine(l.String())
			}
		}
		m.ask = &prompt{text: text, yes: func() tea.Cmd {
			err := ops.RemoveSource(m.w, s)
			done(err)
			m.reload()
			if err == nil {
				m.status = oneLine("removed " + s.Name)
			}
			return nil
		}, no: func() tea.Cmd { return done(nil) }}
		return nil
	})
}

// reload reads the wiki again after something changed it, keeping the reader's place.
func (m *model) reload() {
	pages, err := m.w.Pages()
	if err != nil {
		m.status = oneLine(err.Error())
		return
	}
	sources, err := m.w.Sources()
	if err != nil {
		m.status = oneLine(err.Error())
		return
	}
	m.pages, m.sources = pages, sources
	if m.pending, err = m.w.PendingNames(sources); err != nil {
		m.status = oneLine(err.Error())
	}
	m.over = nil
	m.back, m.forward = nil, nil
	if m.page != nil {
		name := m.page.Name
		m.page = nil
		m.doc = rendered{}
		m.view.SetContentLines(nil)
		m.proof.SetContent("")
		if m.find(name) != nil {
			m.show(name, m.claim)
		} else {
			m.claims, m.focus = nil, focusTree
		}
	}
	m.buildTree()
	at := ""
	if m.files != nil {
		at, m.files = m.files.at, nil
	}
	if m.screen == screenFiles {
		m.files = m.loadFiles()
		m.files.at = at
		m.buildFiles()
		m.showPreview()
	}
	m.loadSources()
	m.layout()
}

// loadSources fills the Sources table.
func (m *model) loadSources() {
	m.pendingFiles = map[string][]string{}
	raw, err := m.w.RawStatus(m.sources)
	if err != nil {
		m.status = oneLine(err.Error())
	}
	rows := make([]table.Row, len(m.sources))
	for i, s := range m.sources {
		for _, r := range raw {
			if r.Status != "" && s.Raw != "" && strings.HasPrefix(r.Path, s.Raw+"/") {
				m.pendingFiles[s.Name] = append(m.pendingFiles[s.Name], r.Path+" · "+r.Status)
			}
		}
		kind, interval, pulled := s.SourceKind, s.Interval, s.Pulled
		if s.Adopted() {
			kind, interval, pulled = "-", "-", "-"
		} else if pulled == "" {
			pulled = "never"
		}
		state := "shipped"
		if s.Proposed {
			state = proposedMark + " proposed"
		}
		name := oneLine(s.Name)
		if m.w.PullFailed(s) {
			name = failedMark + " " + name
		}
		pending := ""
		if n := len(m.pendingFiles[s.Name]); n > 0 {
			pending = pendingMark + " " + strconv.Itoa(n)
		}
		rows[i] = table.Row{name, oneLine(kind), oneLine(interval), state, oneLine(pulled), pending}
	}
	m.table.SetRows(rows)
	m.table.SetCursor(min(max(m.table.Cursor(), 0), max(len(rows)-1, 0)))
}

func newTable() table.Model {
	t := table.New(table.WithFocused(true))
	cell := lipgloss.NewStyle().Padding(0, 1)
	t.SetStyles(table.Styles{Header: bold.Padding(0, 1), Cell: cell, Selected: lipgloss.NewStyle().Reverse(true)})
	return t
}

func (m *model) layoutSources() {
	if m.width == 0 {
		return
	}
	// Each column's width, without the padding either side.
	cols := []table.Column{{Title: "SOURCE"}, {Title: "KIND", Width: 8}, {Title: "EVERY", Width: 6},
		{Title: "STATE", Width: 10}, {Title: "PULLED", Width: 10}, {Title: "PENDING", Width: 7}}
	used := 0
	for _, c := range cols {
		used += c.Width + 2
	}
	cols[0].Width = max(m.width-used, 12)
	m.table.SetColumns(cols)
	m.table.SetWidth(m.width)
	m.table.SetHeight(max(m.bodyHeight()/2, 2))
}

func (m *model) selected() *wiki.Source {
	if i := m.table.Cursor(); i >= 0 && i < len(m.sources) {
		return m.sources[i]
	}
	return nil
}

// showSource scrolls the details back to the top.
func (m *model) showSource() { m.detail = 0 }

func (m *model) sourceDetail(width int) []string {
	s := m.selected()
	if s == nil {
		return []string{"No sources. Press a to add one."}
	}
	lines := []string{title.Render(oneLine(s.Name))}
	add := func(format string, args ...any) {
		lines = append(lines, strings.Split(ansi.Wrap(clean(fmt.Sprintf(format, args...)), max(width, 1), ""), "\n")...)
	}
	if err := m.failures[s.Name]; err != "" {
		add("%s last pull failed: %s", failedMark, err)
	} else if m.w.PullFailed(s) {
		add("%s the last pull on this machine failed", failedMark)
	}
	if s.Description != "" {
		add("%s", oneLine(s.Description))
	}
	if s.Target != "" {
		add("target %s", ops.Visible(s.Target))
	}
	if s.Raw != "" {
		add("raw    %s", s.Raw)
	}
	if s.Index {
		add("an index: pulled, never ingested")
	}
	for _, f := range m.pendingFiles[s.Name] {
		add("%s %s", pendingMark, f)
	}
	return lines
}

func (m *model) sourcesView(height int) string {
	top := m.table.View()
	rest := max(height-lipgloss.Height(top)-1, 0)
	lines := m.sourceDetail(m.width)
	m.detail = min(m.detail, max(len(lines)-rest, 0))
	return pane(top+"\n"+faint.Render(strings.Repeat("─", m.width))+"\n"+strings.Join(lines[m.detail:], "\n"), m.width, height)
}

// promptView is the question waiting for y or n.
func (m *model) promptView(height int) string {
	text := ansi.Hardwrap(ansi.Wordwrap(clean(m.ask.text), max(m.width, 1), ""), max(m.width, 1), true)
	lines := strings.Split(text, "\n")
	// Scrollable, so a long command is never hidden from whoever approves it.
	m.scroll = min(m.scroll, max(len(lines)-height+2, 0))
	return pane(pane(strings.Join(lines[m.scroll:], "\n"), m.width, max(height-2, 1))+"\n\n"+bold.Render("y")+" yes · "+bold.Render("n")+" no (default) · ↑↓ scroll", m.width, height)
}

func (m *model) pressPrompt(msg tea.KeyPressMsg) tea.Cmd {
	p := m.ask
	answer := p.no
	switch msg.String() {
	case "y", "Y":
		answer = p.yes
	case "n", "N", "esc", "enter":
	case "up", "k":
		m.scroll = max(m.scroll-1, 0)
		return nil
	case "down", "j":
		m.scroll++
		return nil
	default:
		return nil
	}
	m.ask, m.scroll = nil, 0
	if answer != nil {
		return answer()
	}
	m.discard()
	return nil
}

func (m *model) pressSources(msg tea.KeyPressMsg) tea.Cmd {
	is := func(b key.Binding) bool { return key.Matches(msg, b) }
	before := m.table.Cursor()
	switch {
	case is(keymap.Up):
		m.table.MoveUp(1)
	case is(keymap.Down):
		m.table.MoveDown(1)
	case is(keymap.PageUp):
		m.detail = max(m.detail-5, 0)
	case is(keymap.PageDown):
		m.detail += 5
	case is(keymap.PullDue):
		return m.startPull("")
	case is(keymap.PullOne):
		if s := m.selected(); s != nil {
			return m.startPull(s.Name)
		}
	case is(keymap.Remove):
		return m.remove()
	case is(keymap.Add):
		return m.add(Add{AskIndex: true})
	case is(keymap.Edit):
		if s := m.selected(); s != nil {
			return m.edit(s.Name)
		}
	case is(keymap.Rename):
		if s := m.selected(); s != nil {
			return m.rename(s.Name)
		}
	case is(keymap.Follow):
		if s := m.selected(); s != nil && slices.ContainsFunc(m.pages, func(p wiki.Page) bool { return p.Name == s.Name }) {
			m.switchTo(screenRead)
			m.visit(s.Name)
		}
	}
	if m.table.Cursor() != before {
		m.showSource()
	}
	return nil
}

// sourcesKeys is the Sources screen's footer.
type sourcesKeys struct{}

func sourcesBindings() keys {
	k := keymap
	k.Up.SetHelp("↑/k", "up")
	k.Down.SetHelp("↓/j", "down")
	k.Follow.SetHelp("⏎", "read")
	k.PageDown.SetHelp("pgdn", "scroll details")
	return k
}

func (sourcesKeys) ShortHelp() []key.Binding {
	k := sourcesBindings()
	return []key.Binding{k.Add, k.PullDue, k.PullOne, k.Edit, k.Rename, k.Remove, k.Follow, k.Find, k.Help, k.Quit}
}

func (sourcesKeys) FullHelp() [][]key.Binding {
	k := sourcesBindings()
	return [][]key.Binding{
		{k.Up, k.Down, k.PageUp, k.PageDown},
		{k.Add, k.PullDue, k.PullOne, k.Edit, k.Rename, k.Remove, k.Follow},
		{k.Read, k.Files, k.Sources},
		{k.Find, k.Help, k.Quit},
	}
}
