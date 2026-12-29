package ops

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/linaking/loremd/v2/internal/connector"
	"github.com/linaking/loremd/v2/internal/wiki"
)

// AnswerKinds are the page kinds a filed answer can have.
func AnswerKinds(w *wiki.Wiki) []string {
	var kinds []string
	for _, k := range w.Config.PageKinds {
		if k.Name != wiki.SummaryPageKind {
			kinds = append(kinds, k.Name)
		}
	}
	return kinds
}

// TitleProblem says why a new page of kind can't have title, or "" if it can.
func TitleProblem(w *wiki.Wiki, kind, title string) (string, error) {
	if err := wiki.ValidName(title); err != nil {
		return err.Error(), nil
	}
	name := w.PageName(kind, title)
	if taken, err := w.NameTaken(name); taken || err != nil {
		return fmt.Sprintf("the name %q is taken", name), err
	}
	return "", nil
}

// QuestionTitle is a page title made from a question: whole words, up to about 60 characters.
func QuestionTitle(question string) string {
	words := strings.FieldsFunc(question, func(r rune) bool { return r <= ' ' || strings.ContainsRune(`/\:[]#^|"?*<>`, r) })
	name := ""
	for _, word := range words {
		if name != "" && len([]rune(name+" "+word)) > 60 {
			break
		}
		name += " " + word
	}
	return strings.Trim(name, ". ")
}

// File files a as a page and commits it the way loremd commit does. The title and
// kind must already have passed TitleProblem and AnswerKinds.
func File(w *wiki.Wiki, a *wiki.Answer, title, kind string) (Committed, error) {
	return locked(w, "file", func() (Committed, error) {
		if err := w.FileAnswer(a, title, kind, OneLine(a.Question)); err != nil {
			return Committed{}, err
		}
		return Commit(w, "file", w.PageName(kind, title))
	})
}

// offerRE is the offer instructions/query.md has the agent make for a page an index links to.
var offerRE = regexp.MustCompile("`(https?://[^`\\s]+)` covers it\\. Ingest it\\?")

// OfferedLinks are the pages an answer offers to ingest.
func OfferedLinks(w *wiki.Wiki, answer string) []string {
	var links []string
	for _, m := range offerRE.FindAllStringSubmatch(answer, -1) {
		// The link is the agent's word: offer only what it could have fetched.
		if MayFetch(w, m[1]) == nil {
			links = append(links, m[1])
		}
	}
	return links
}

// MayFetch checks that target is on the host of one of w's url sources, and that a
// person approved that host here. A source alone isn't enough, as a teammate can
// push one, nor is an approval left over from a removed source.
func MayFetch(w *wiki.Wiki, target string) error {
	host, err := connector.ApprovalScope("url", target)
	if err != nil {
		return err
	}
	srcs, err := w.Sources()
	if err != nil {
		return err
	}
	registered := slices.ContainsFunc(srcs, func(s *wiki.Source) bool {
		on, err := connector.ApprovalScope("url", s.Target)
		return s.SourceKind == "url" && err == nil && on == host
	})
	if !registered {
		return fmt.Errorf("no url source of this wiki is on %s", Visible(host))
	}
	approved, err := w.Approved(&wiki.Source{SourceKind: "url", Target: target})
	if err == nil && !approved {
		err = errors.New(Visible(host) + " isn't approved on this machine. A person can approve it by running `loremd pull <source>` in a terminal.")
	}
	return err
}
