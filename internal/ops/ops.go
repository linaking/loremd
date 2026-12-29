// Package ops is the work behind loremd's commands, for any front end. Nothing in
// it prompts, writes to the terminal or approves a source: the caller asks the
// person between calls and shows what comes back.
package ops

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/linaking/loremd/v2/internal/wiki"
)

// Visible quotes a string holding anything that doesn't print, such as an escape
// sequence, so a pushed target can't hide part of itself from the person approving it.
func Visible(s string) string {
	if strings.ContainsFunc(s, func(r rune) bool { return !unicode.IsPrint(r) }) || !utf8.ValidString(s) {
		return strconv.Quote(s)
	}
	return s
}

// OneLine collapses a string's whitespace, newlines included.
func OneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// ShellQuote quotes s as one word for sh.
func ShellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// Printable drops control characters, so an answer can't send the terminal escape sequences.
func Printable(s string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return -1
		}
		return r
	}, s))
}

// FindSource finds a source by name, ignoring case.
func FindSource(srcs []*wiki.Source, name string) (*wiki.Source, error) {
	i := slices.IndexFunc(srcs, func(s *wiki.Source) bool { return strings.EqualFold(s.Name, name) })
	if i < 0 {
		return nil, fmt.Errorf("no source named %q", name)
	}
	return srcs[i], nil
}

// StillPending ends a message about a session that didn't commit.
func StillPending(s *wiki.Lock) string {
	if len(s.Batch) == 0 {
		return ""
	}
	return ", and its batch is still pending"
}

// Init starts a wiki at dir under name, and makes it the default if asked. ignored
// reports that an enclosing repo ignores the folder.
func Init(dir, name string, makeDefault bool) (w *wiki.Wiki, ignored bool, err error) {
	uc, err := wiki.LoadUserConfig()
	if err != nil {
		return nil, false, err
	}
	if _, taken := uc.Wikis[name]; taken {
		return nil, false, fmt.Errorf("a wiki named %q already exists; pass another --name", name)
	}
	w, ignored, err = wiki.Init(dir, name)
	if err != nil {
		return nil, false, err
	}
	if err := uc.AddWiki(name, w.Root); err != nil {
		return nil, false, err
	}
	if makeDefault {
		uc.Default = name
	}
	return w, ignored, uc.Save()
}

// Abort releases an open session's lock, leaves its edits in place and returns it.
func Abort(w *wiki.Wiki) (*wiki.Lock, error) {
	s := w.Session()
	if s == nil {
		return nil, errors.New("no session is open")
	}
	return s, w.Unlock()
}
