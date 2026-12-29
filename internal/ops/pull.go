package ops

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/linaking/loremd/v2/internal/connector"
	"github.com/linaking/loremd/v2/internal/wiki"
)

// PendingSource is a source waiting for the agent, as --pending prints it.
type PendingSource struct {
	Source string `json:"source"`
	connector.Round
}

// Due is the source named, due or not, or with "" every source that's due. An
// adopted source is never in it. failed hears of each source that can't be judged.
func Due(w *wiki.Wiki, name string, now time.Time, failed func(*wiki.Source, error)) (due []*wiki.Source, adopted *wiki.Source, err error) {
	srcs, err := w.Sources()
	if err != nil {
		return nil, nil, err
	}
	if name != "" {
		s, err := FindSource(srcs, name)
		if err != nil {
			return nil, nil, err
		}
		if s.Adopted() {
			return nil, s, nil
		}
		return []*wiki.Source{s}, nil, nil
	}
	for _, s := range srcs {
		if s.Adopted() {
			continue
		}
		isDue, err := s.Due(now)
		if err != nil {
			failed(s, err)
		} else if isDue {
			due = append(due, s)
		}
	}
	return due, nil, nil
}

// Ready is a source the caller has found approved, with its connector.
type Ready struct {
	Source    *wiki.Source
	Connector connector.Connector
}

// Pulled is what a pull did.
type Pulled struct {
	Names     []string // the sources pulled
	Committed bool     // false with Names set means none had anything new
	Waiting   []PendingSource
}

// Pull pulls each source and commits them together. The caller holds the lock and
// has settled every approval. start and failed report progress: a failed source
// doesn't stop the rest.
func Pull(w *wiki.Wiki, ready []Ready, d connector.Delivery, now time.Time, start func(*wiki.Source), failed func(*wiki.Source, error)) (p Pulled, err error) {
	var srcs []*wiki.Source
	for _, r := range ready {
		s := r.Source
		start(s)
		err := w.Deliver(s, r.Connector, d, now)
		var needs *wiki.NeedsAgentError
		if errors.As(err, &needs) {
			p.Waiting = append(p.Waiting, PendingSource{s.Name, needs.Round})
			continue
		}
		if err != nil {
			failed(s, err)
			continue
		}
		p.Names = append(p.Names, s.Name)
		srcs = append(srcs, s)
	}
	if len(srcs) > 0 {
		_, p.Committed, err = w.Commit("pull", strings.Join(p.Names, ", "), srcs...)
	}
	return p, err
}

// Pending asks the connectors again which calls they need. The same target and
// pull record give the same calls, so nothing pending is ever stored.
func Pending(w *wiki.Wiki, due []*wiki.Source, failed func(*wiki.Source, error)) []PendingSource {
	waiting := []PendingSource{}
	for _, s := range due {
		if connector.BuiltIn(s.SourceKind) {
			continue // never needs the agent, so don't pull it just to find out
		}
		c, err := connector.Get(s.SourceKind)
		if err != nil {
			failed(s, err)
			continue
		}
		round, err := w.Pending(s, c)
		if err != nil {
			failed(s, err)
		} else if round != nil {
			waiting = append(waiting, PendingSource{s.Name, *round})
		}
	}
	return waiting
}

// WriteCalls writes the calls waiting sources need, as the JSON the agent reads.
func WriteCalls(out io.Writer, waiting []PendingSource) error {
	enc := json.NewEncoder(out)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	return enc.Encode(waiting)
}

// deliveredEnv names the file where pull --deliver notes each source it finished, so
// the loremd that started the agent knows. The wiki can't tell it: pulling unchanged
// content again on the same day changes nothing there.
const deliveredEnv = "LOREMD_DELIVERED"

// NoteDelivered records that a delivery finished source, if a loremd is waiting to know.
func NoteDelivered(source string) error {
	path := os.Getenv(deliveredEnv)
	if path == "" {
		return nil
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(f, source)
	return errors.Join(err, f.Close())
}

// PullWithAgent has run give the agent the waiting sources, and returns those it
// finished and those still waiting. The caller must have released the lock,
// because the agent's loremd pull --deliver takes it.
func PullWithAgent(w *wiki.Wiki, waiting []PendingSource, run func(doc string) error) (done []string, left []PendingSource, err error) {
	dir, err := AgentDir()
	if err != nil {
		return nil, waiting, err
	}
	// Under the agent's own folder, where it may write files.
	results, err := os.MkdirTemp(dir, "pull-")
	if err != nil {
		return nil, waiting, err
	}
	defer os.RemoveAll(results)
	note := filepath.Join(results, "delivered")
	if err := os.WriteFile(note, nil, 0o600); err != nil {
		return nil, waiting, err
	}
	if err := os.Setenv(deliveredEnv, note); err != nil { // the agent inherits the environment
		return nil, waiting, err
	}
	defer os.Unsetenv(deliveredEnv)

	doc, err := pullDocument(w, results, waiting)
	if err != nil {
		return nil, waiting, err
	}
	runErr := run(doc)
	b, err := os.ReadFile(note)
	if err != nil {
		return nil, waiting, errors.Join(runErr, err)
	}
	delivered := strings.Split(string(b), "\n")
	var tools []string
	for _, p := range waiting {
		if slices.Contains(delivered, p.Source) {
			done = append(done, p.Source)
			continue
		}
		left = append(left, p)
		for _, c := range p.Calls {
			if !slices.Contains(tools, c.Tool) {
				tools = append(tools, c.Tool)
			}
		}
	}
	if runErr != nil || len(left) == 0 {
		return done, left, runErr
	}
	path, err := wiki.UserConfigPath()
	if err != nil {
		return done, left, err
	}
	return done, left, fmt.Errorf("the agent left %d source(s) unfinished. Check that it may use %s: allow tools in the agent command in %s, or in the agent's own settings",
		len(left), Visible(strings.Join(tools, ", ")), path)
}
