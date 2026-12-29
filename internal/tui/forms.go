package tui

import (
	"errors"
	"fmt"
	"io"
	"net/url"
	"path"
	"strings"
	"time"

	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/linaking/loremd/v2/internal/connector"
	"github.com/linaking/loremd/v2/internal/ops"
	"github.com/linaking/loremd/v2/internal/wiki"
)

// Commands is what the app borrows from the command tree.
type Commands struct {
	// Add asks what a new source needs before its preview.
	Add func(Add) (*huh.Form, func() (ops.NewSourceValues, error))
	// Edit asks what to change about a source.
	Edit func(*wiki.Source) (*huh.Form, func() (every, target string, proposed *bool, err error))
	// Preview shows what adding a source would pull.
	Preview func(connector.Preview) string
	// Agent has the agent finish the pulls only it can make, and sends AgentDone.
	Agent func([]ops.PendingSource) tea.Cmd
}

// Add is what's already settled about a source being added.
type Add struct {
	Args                            []string // the source kind and target, if given
	Values                          ops.NewSourceValues
	Title                           string // the summary page's, if given
	AskIndex, TrackSet, ProposedSet bool
}

// What a command that was missing arguments opens the app to do.
const (
	StartApp = iota
	StartSources
	StartAdd
	StartEdit
	StartRename
)

// Start is what the app does when it opens.
type Start struct {
	Screen int
	Name   string // the source or page, for StartEdit and StartRename
	Add    Add
}

// CancelForm gives up the form that's up.
type CancelForm struct{ Err error }

// AgentDone is the end of the agent's run.
type AgentDone struct {
	Left []ops.PendingSource
	Err  error
}

// form is the huh form over the screen.
type form struct {
	f    *huh.Form
	done func() tea.Cmd
}

// adding is a source on its way into the wiki.
type adding struct {
	add      Add
	values   ops.NewSourceValues
	src      *wiki.Source
	c        connector.Connector
	preview  string
	title    string
	approved bool
}

type previewed struct {
	p   connector.Preview
	err error
}

type sourceAdded struct {
	name  string
	round *connector.Round
	err   error
}

func (m *model) begin(s Start) tea.Cmd {
	if s.Screen == StartApp {
		return nil
	}
	if s.Screen == StartRename {
		if s.Name == "" {
			m.status = "open a page and press r to rename it"
			return nil
		}
		if !m.show(s.Name, 0) {
			return nil
		}
		m.focus = focusPage
		return m.rename(m.page.Name)
	}
	m.switchTo(screenSources)
	switch s.Screen {
	case StartAdd:
		return m.add(s.Add)
	case StartEdit:
		for i, src := range m.sources {
			if strings.EqualFold(src.Name, s.Name) {
				m.table.SetCursor(i)
				return m.edit(src.Name)
			}
		}
		m.status = oneLine("no source named " + s.Name)
	}
	return nil
}

func (m *model) showForm(f *huh.Form, done func() tea.Cmd) tea.Cmd {
	// The 16 ANSI colors only (ADR 0003).
	m.form = &form{f: f.WithTheme(huh.ThemeFunc(huh.ThemeBase16)).WithShowHelp(false), done: done}
	m.detail = 0
	m.layoutForm()
	return m.form.f.Init()
}

// formWidth is the form's, beside a preview when there's room for both.
func (m *model) formWidth() int {
	if m.adding != nil && !m.narrow() {
		return m.width / 2
	}
	return m.width
}

func (m *model) layoutForm() {
	if m.form == nil || m.width == 0 {
		return
	}
	h := m.bodyHeight()
	if m.adding != nil && m.narrow() {
		h = max(h*2/3, 1)
	}
	m.form.f.WithWidth(m.formWidth()).WithHeight(h)
}

func (m *model) updateForm(msg tea.Msg) tea.Cmd {
	current := m.form
	_, cmd := current.f.Update(msg)
	if current.f.State != huh.StateCompleted {
		return cmd
	}
	m.form = nil
	return current.done()
}

func (m *model) pressForm(msg tea.KeyPressMsg) tea.Cmd {
	switch msg.String() {
	case "esc":
		m.cancelForm(nil)
		return nil
	case "pgup":
		m.detail = max(m.detail-5, 0)
		return nil
	case "pgdown":
		m.detail += 5
		return nil
	}
	return m.updateForm(msg)
}

// discard gives up what's half done, and the lock with it.
func (m *model) discard() {
	if m.adding != nil {
		if held, ok := m.adding.c.(io.Closer); ok {
			if err := held.Close(); err != nil {
				m.status = oneLine(err.Error())
			}
		}
		m.adding = nil
	}
	m.form = nil
	m.unlock()
}

func (m *model) cancelForm(err error) {
	m.discard()
	m.detail = 0
	if err != nil {
		m.status = oneLine(err.Error())
	}
}

func (m *model) formView(height int) string {
	var view string
	if m.form != nil {
		view = m.form.f.View()
	}
	a := m.adding
	if a == nil {
		return pane(view, m.width, height)
	}
	width := m.width
	if !m.narrow() {
		width = m.width - m.formWidth() - 2
	}
	text := a.preview
	if text == "" {
		text = faint.Render("The preview of what would be pulled appears here.")
	}
	lines := strings.Split(ansi.Hardwrap(text, max(width, 1), true), "\n")
	rows := height
	if m.narrow() {
		rows = height - max(height*2/3, 1) - 1
	}
	m.detail = min(m.detail, max(len(lines)-rows, 0))
	side := strings.Join(lines[m.detail:], "\n")
	if m.narrow() {
		return pane(view, m.width, height-max(rows, 0)-1) + "\n" + faint.Render(strings.Repeat("─", m.width)) + "\n" + pane(side, m.width, max(rows, 0))
	}
	sep := faint.Render(strings.TrimSuffix(strings.Repeat("│ \n", height), "\n"))
	return lipgloss.JoinHorizontal(lipgloss.Top, pane(view, m.formWidth(), height), sep, pane(side, width, height))
}

// busy starts a spinner for work that runs off the screen's loop.
func (m *model) busy(label string, work tea.Cmd) tea.Cmd {
	m.job = &job{name: label, spinner: spinner.New(spinner.WithStyle(cursor))}
	return tea.Batch(work, m.job.spinner.Tick)
}

func (m *model) add(add Add) tea.Cmd {
	if m.job != nil {
		m.status = "a pull is running"
		return nil
	}
	a := &adding{add: add}
	f, answers := m.cmds.Add(add)
	if f == nil {
		_, err := answers()
		m.cancelForm(err)
		return nil
	}
	m.adding = a
	return m.showForm(f, func() tea.Cmd {
		v, err := answers()
		if err != nil {
			m.cancelForm(err)
			return nil
		}
		a.values = v
		// Whether it's an index is asked with the preview, and doesn't change it.
		v.Index, v.Description = false, ""
		if a.src, err = ops.NewSource(v); err != nil {
			m.cancelForm(err)
			return nil
		}
		cmd := m.withLock("add", func() tea.Cmd {
			if a.c, err = connector.Get(v.SourceKind); err != nil {
				m.cancelForm(err)
				return nil
			}
			c, target := a.c, a.src.Target
			return m.busy("reading what would be pulled", func() tea.Msg {
				p, err := c.Preview(connector.Request{Protocol: connector.Protocol, Message: "preview", Target: target})
				return previewed{p, err}
			})
		})
		if !m.locked && m.ask == nil {
			status := m.status
			m.discard()
			m.status = status
		}
		return cmd
	})
}

// previewed asks for the page's title and whether to add the source.
func (m *model) previewed(msg previewed) tea.Cmd {
	m.job = nil
	a := m.adding
	if a == nil || msg.err != nil || m.quitting {
		m.cancelForm(msg.err)
		if m.quitting {
			return tea.Quit
		}
		return nil
	}
	a.preview = m.cmds.Preview(msg.p)
	a.title = a.add.Title
	if a.title == "" {
		if a.title = msg.p.Title; wiki.ValidName(a.title) != nil {
			a.title = wiki.AsName(a.title)
		}
	}
	var fields []huh.Field
	index := a.values.Index
	if a.values.SourceKind == "url" && a.add.AskIndex {
		u, err := url.Parse(a.src.Target)
		index = err == nil && path.Base(u.Path) == "llms.txt"
		fields = append(fields, huh.NewConfirm().Title("Is it an index of links, to follow and never ingest?").Value(&index))
	}
	var ok bool
	fields = append(fields,
		huh.NewInput().Title("Page title").Value(&a.title).Validate(func(t string) error {
			problem, err := ops.TitleProblem(m.w, wiki.SummaryPageKind, t)
			if err == nil && problem != "" {
				err = errors.New(oneLine(problem))
			}
			return err
		}),
		huh.NewConfirm().Title("Add it?").Value(&ok))
	groups := make([]*huh.Group, len(fields))
	for i, f := range fields {
		groups[i] = huh.NewGroup(f)
	}
	return m.showForm(huh.NewForm(groups...), func() tea.Cmd {
		if !ok {
			m.cancelForm(nil)
			m.status = "not added"
			return nil
		}
		v := a.values
		v.Index = index
		src, err := ops.NewSource(v)
		if err != nil {
			m.cancelForm(err)
			return nil
		}
		// The target the preview read, which tracking a branch rewrote.
		src.Target, a.src = a.src.Target, src
		return m.approveAdd()
	})
}

// approveAdd asks for the new source's approval, if this machine hasn't given it.
func (m *model) approveAdd() tea.Cmd {
	a := m.adding
	a.src.Name = m.w.PageName(wiki.SummaryPageKind, a.title)
	approved, err := m.w.Approved(a.src)
	if err != nil {
		m.cancelForm(err)
		return nil
	}
	if a.approved = approved; approved {
		return m.write()
	}
	can, ok := a.c.(connector.Approvable)
	if !ok {
		m.cancelForm(fmt.Errorf("a %s source can't be approved", a.src.SourceKind))
		return nil
	}
	text, err := can.ApprovalText(a.src.Target)
	if err != nil {
		m.cancelForm(err)
		return nil
	}
	m.ask = &prompt{text: approvalQuestion(a.src, text), yes: func() tea.Cmd {
		if err := m.w.Approve(a.src, time.Now()); err != nil {
			m.cancelForm(err)
			return nil
		}
		a.approved = true
		return m.write()
	}, no: m.write}
	return nil
}

// write adds the confirmed source and pulls it, if it's approved.
func (m *model) write() tea.Cmd {
	a, w := m.adding, m.w
	title, src, c, approved := a.title, a.src, a.c, a.approved
	return m.busy("adding "+title, func() tea.Msg {
		if err := w.AddSource(title, src); err != nil {
			return sourceAdded{err: err}
		}
		round, err := ops.FinishAdd(w, src.Name, src, c, approved, time.Now())
		return sourceAdded{name: src.Name, round: round, err: err}
	})
}

func (m *model) added(msg sourceAdded) tea.Cmd {
	m.job = nil
	approved, raw := false, ""
	if a := m.adding; a != nil {
		approved, raw = a.approved, a.src.Raw
	}
	m.discard()
	m.reload()
	var agent tea.Cmd
	var parts []string
	switch {
	case msg.err != nil:
		parts = []string{msg.err.Error()}
	case !approved:
		parts = []string{"added " + msg.name + " without pulling it: not approved"}
	case msg.round != nil:
		parts = []string{"added " + msg.name}
		agent = m.needsAgent([]ops.PendingSource{{Source: msg.name, Round: *msg.round}}, &parts)
	default:
		parts = []string{"added " + msg.name + " and pulled it into " + raw}
	}
	m.status = oneLine(strings.Join(parts, " · "))
	for i, s := range m.sources {
		if s.Name == msg.name {
			m.table.SetCursor(i)
		}
	}
	m.showSource()
	if m.quitting {
		return tea.Quit
	}
	return agent
}

// needsAgent starts the agent on what only it can pull, or says to.
func (m *model) needsAgent(waiting []ops.PendingSource, parts *[]string) tea.Cmd {
	if len(waiting) == 0 {
		return nil
	}
	if m.cmds.Agent != nil && !m.quitting {
		return m.cmds.Agent(waiting)
	}
	for _, p := range waiting {
		*parts = append(*parts, fmt.Sprintf("needs the agent: run loremd pull %q", p.Source))
	}
	return nil
}

func (m *model) agentDone(msg AgentDone) {
	m.reload()
	switch {
	case msg.Err != nil:
		m.status = oneLine(msg.Err.Error())
	case len(msg.Left) > 0:
		var names []string
		for _, p := range msg.Left {
			names = append(names, p.Source)
		}
		m.status = oneLine("still needs the agent (loremd pull --pending --due): " + strings.Join(names, ", "))
	default:
		m.status = "the agent pulled what needed it"
	}
}

func approvalQuestion(s *wiki.Source, text string) string {
	return fmt.Sprintf("Approval needed: %s is a %s source, and this machine hasn't approved it.\n\n%s\n\nApprove this on this machine?",
		ops.Visible(s.Name), ops.Visible(s.SourceKind), ops.Visible(text))
}

// finished releases the lock after a change, and shows the wiki as it is now.
func (m *model) finished(status string, err error) {
	m.unlock()
	m.reload()
	if err != nil {
		status = err.Error()
	}
	m.status = oneLine(status)
}

func (m *model) edit(name string) tea.Cmd {
	if m.job != nil {
		m.status = "a pull is running"
		return nil
	}
	return m.withLock("edit", func() tea.Cmd {
		srcs, err := m.w.Sources()
		var s *wiki.Source
		if err == nil {
			s, err = ops.FindSource(srcs, name)
		}
		if err != nil {
			m.finished("", err)
			return nil
		}
		f, answers := m.cmds.Edit(s)
		return m.showForm(f, func() tea.Cmd {
			every, target, proposed, err := answers()
			if err == nil && every == "" && target == "" && proposed == nil {
				m.finished("not changed", nil)
				return nil
			}
			if err == nil {
				err = ops.EditSource(m.w, s, every, target, proposed)
			}
			status := "edited " + s.Name
			if target != "" {
				status += " · press p to pull the new target"
			}
			m.finished(status, err)
			return nil
		})
	})
}

func (m *model) rename(page string) tea.Cmd {
	if m.job != nil {
		m.status = "a pull is running"
		return nil
	}
	return m.withLock("rename", func() tea.Cmd {
		// Checked before asking, so nobody answers for nothing.
		if err := m.w.CheckClean(); err != nil {
			m.unlock()
			m.status = oneLine(err.Error())
			return nil
		}
		var title string
		field := huh.NewInput().Title("New title for " + oneLine(page)).Value(&title)
		return m.showForm(huh.NewForm(huh.NewGroup(field)), func() tea.Cmd {
			if strings.TrimSpace(title) == "" {
				m.unlock()
				m.status = "not renamed"
				return nil
			}
			old, name, err := m.w.Rename(page, title)
			reading := m.page != nil && m.page.Name == old
			if reading {
				m.page = nil // reload would look for the old name
			}
			m.finished("renamed "+old+" to "+name, err)
			if reading {
				if err != nil {
					name = page
				}
				m.show(name, 0)
			}
			return nil
		})
	})
}
