package cli

import (
	"bytes"
	"io"

	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	"github.com/linaking/loremd/v2/internal/connector"
	"github.com/linaking/loremd/v2/internal/ops"
	"github.com/linaking/loremd/v2/internal/tui"
	"github.com/linaking/loremd/v2/internal/wiki"
	"github.com/spf13/cobra"
)

// form is questions as one huh form, not yet run.
func form(questions []question) *huh.Form {
	groups := make([]*huh.Group, len(questions))
	for i, q := range questions {
		groups[i] = huh.NewGroup(q.field)
		if q.hide != nil {
			groups[i].WithHideFunc(q.hide)
		}
	}
	return huh.NewForm(groups...)
}

// appCommands is what the app borrows from the commands: their questions, how they
// show a preview, and the agent run.
func appCommands(cmd *cobra.Command, w *wiki.Wiki) tui.Commands {
	return tui.Commands{
		Add: func(add tui.Add) (*huh.Form, func() (ops.NewSourceValues, error)) {
			v := add.Values
			a := &addAnswers{args: add.Args, every: v.Every, branch: v.Branch, once: v.Once, track: v.Track, proposed: v.Proposed,
				trackSet: add.TrackSet, proposedSet: add.ProposedSet}
			questions, field, finish := addQuestions(a)
			if len(add.Args) == 1 {
				// A source kind that won't do is said before anything's asked.
				if _, err := finish(nil); err != nil {
					return nil, func() (ops.NewSourceValues, error) { return v, err }
				}
			}
			// Interrupting would quit the app, so only the form is given up.
			field.abort = func(err error) tea.Cmd { return func() tea.Msg { return tui.CancelForm{Err: err} } }
			return form(questions), func() (ops.NewSourceValues, error) {
				args, err := finish(nil)
				if err != nil {
					return v, err
				}
				v.SourceKind, v.Target, v.Every, v.Branch, v.Track, v.Proposed = args[0], args[1], a.every, a.branch, a.track, a.proposed
				return v, nil
			}
		},
		Edit: func(s *wiki.Source) (*huh.Form, func() (string, string, *bool, error)) {
			questions, finish := editQuestions(s)
			return form(questions), finish
		},
		Preview: func(p connector.Preview) string {
			var b bytes.Buffer
			printPreview(&b, p)
			return b.String()
		},
		Agent: func(waiting []ops.PendingSource) tea.Cmd {
			run := &agentRun{cmd: cmd, w: w, waiting: waiting}
			return tea.Exec(run, func(err error) tea.Msg { return tui.AgentDone{Left: run.waiting, Err: err} })
		},
	}
}

// agentRun has the agent finish pulls while the app is suspended.
type agentRun struct {
	cmd     *cobra.Command
	w       *wiki.Wiki
	waiting []ops.PendingSource // what's left after Run
}

func (r *agentRun) Run() (err error) {
	r.waiting, err = pullWithAgent(r.cmd, r.w, r.waiting)
	return err
}

// The command already has the terminal's streams.
func (*agentRun) SetStdin(io.Reader)  {}
func (*agentRun) SetStdout(io.Writer) {}
func (*agentRun) SetStderr(io.Writer) {}
