package ops

import (
	"errors"
	"fmt"
	"time"

	"github.com/linaking/loremd/v2/internal/connector"
	"github.com/linaking/loremd/v2/internal/wiki"
)

// NewSourceValues is what a person chose for a source being added.
type NewSourceValues struct {
	SourceKind, Target, Every, Branch, Description string
	Once, Track, Proposed, Index                   bool
}

// NewSource checks v and makes the source to add, not yet written.
func NewSource(v NewSourceValues) (*wiki.Source, error) {
	target := v.Target
	if v.Index && v.SourceKind != "url" {
		return nil, errors.New("--index is only for a url source")
	}
	if v.Description != "" && !v.Index {
		return nil, errors.New("--description needs --index; ingest writes every other source's")
	}
	if v.Track {
		if v.SourceKind != "git" {
			return nil, errors.New("--track is only for a git source")
		}
		var err error
		if target, err = connector.Track(target, v.Branch); err != nil {
			return nil, err
		}
	}
	interval := v.Every
	switch {
	case v.Once && v.Every != "":
		return nil, errors.New("pass --every or --once, not both")
	case v.Once:
		interval = "once"
	case v.Every == "":
		return nil, errors.New("missing --every or --once (no terminal to prompt at)")
	}
	if _, err := wiki.ParseInterval(interval); err != nil {
		return nil, err
	}
	return &wiki.Source{SourceKind: v.SourceKind, Target: target, Interval: interval, Proposed: v.Proposed,
		Index: v.Index, Description: OneLine(v.Description)}, nil
}

// FinishAdd pulls and commits src, which w.AddSource has written under name. An
// unapproved source is committed unpulled. A source only the agent can pull
// returns the calls it needs. A failed pull removes the source.
func FinishAdd(w *wiki.Wiki, name string, src *wiki.Source, c connector.Connector, approved bool, now time.Time) (*connector.Round, error) {
	var needs *wiki.NeedsAgentError
	if approved {
		if err := w.Pull(src, c, now); err != nil && !errors.As(err, &needs) {
			return nil, errors.Join(err, w.RemoveSource(src))
		}
	}
	if _, _, err := w.Commit("add", name, src); err != nil {
		return nil, err
	}
	if needs != nil {
		return &needs.Round, nil
	}
	return nil, nil
}

// EditSource changes s and commits. An empty every or target, or a nil proposed,
// leaves it as it is. The caller holds the lock.
func EditSource(w *wiki.Wiki, s *wiki.Source, every, target string, proposed *bool) error {
	if s.Adopted() && (every != "" || target != "") {
		return fmt.Errorf("%s has no connector, so only --proposed and --shipped apply", s.Name)
	}
	if err := s.Edit(every, target, proposed); err != nil {
		return err
	}
	_, _, err := w.Commit("edit", s.Name)
	return err
}

// RemoveSource removes s and commits, links to it or not: the caller checks
// w.LinksTo first. The caller holds the lock.
func RemoveSource(w *wiki.Wiki, s *wiki.Source) error {
	if err := w.RemoveSource(s); err != nil {
		return err
	}
	_, _, err := w.Commit("remove", s.Name)
	return err
}
