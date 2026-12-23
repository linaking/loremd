package wiki

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"go.yaml.in/yaml/v4"
)

// Answer is a query answer kept in .loremd/answers, which git ignores.
type Answer struct {
	ID       string `yaml:"-"` // the filename stem, which sorts by time
	Question string `yaml:"question"`
	Text     string `yaml:"-"`
}

const keptAnswers = 20

func (w *Wiki) answersDir() string { return filepath.Join(w.Root, ".loremd", "answers") }

// KeepAnswer saves an answer and deletes all but the last 20.
func (w *Wiki) KeepAnswer(question, text string, now time.Time) (*Answer, error) {
	a := &Answer{Question: question, Text: text}
	content, err := pageContent(a, text)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(w.answersDir(), 0o755); err != nil {
		return nil, err
	}
	// An ID already taken moves on by a millisecond, so IDs stay unique and still sort by time.
	for ; ; now = now.Add(time.Millisecond) {
		a.ID = now.UTC().Format("20060102-150405.000")
		f, err := os.OpenFile(filepath.Join(w.answersDir(), a.ID+".md"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		_, err = f.Write(content)
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return nil, err
		}
		break
	}
	ids, err := w.answerIDs()
	if err != nil {
		return nil, err
	}
	for _, id := range ids[min(keptAnswers, len(ids)):] {
		if err := os.Remove(filepath.Join(w.answersDir(), id+".md")); err != nil {
			return nil, err
		}
	}
	return a, nil
}

// answerIDs lists the kept answers, newest first.
func (w *Wiki) answerIDs() ([]string, error) {
	entries, err := os.ReadDir(w.answersDir())
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	var ids []string
	for _, e := range slices.Backward(entries) {
		if id, ok := strings.CutSuffix(e.Name(), ".md"); ok {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

// Answers reads the kept answers, newest first.
func (w *Wiki) Answers() ([]*Answer, error) {
	ids, err := w.answerIDs()
	if err != nil {
		return nil, err
	}
	var answers []*Answer
	for _, id := range ids {
		a := &Answer{ID: id}
		path := filepath.Join(w.answersDir(), id+".md")
		if err := readFrontmatter(path, a); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		lines, start, err := readBody(path)
		if err != nil {
			return nil, err
		}
		a.Text = strings.TrimSpace(strings.Join(lines[start:], "\n"))
		answers = append(answers, a)
	}
	return answers, nil
}

// PagesCited lists the wiki's pages that text links to, in order: summary pages come
// last, since an answer comes from the pages that cite them.
func (w *Wiki) PagesCited(text string) ([]string, error) {
	pages, err := w.pages()
	if err != nil {
		return nil, err
	}
	var cited, summaries []string
	for _, l := range parse(strings.Split(text, "\n"), 0).links {
		i := slices.IndexFunc(pages, func(p page) bool { return strings.EqualFold(p.Name, l.target) })
		switch {
		case i < 0:
		case pages[i].PageKind == SummaryPageKind:
			summaries = append(summaries, pages[i].Name)
		default:
			cited = append(cited, pages[i].Name)
		}
	}
	return append(cited, summaries...), nil
}

// FileAnswer writes a as a page of kind titled title, in the folder <kind>. Its parent is the first page the
// answer cites, so it's never an orphan. The caller holds the lock and commits.
func (w *Wiki) FileAnswer(a *Answer, title, kind, description string) error {
	if err := ValidName(title); err != nil {
		return err
	}
	name := w.PageName(kind, title)
	taken, err := w.NameTaken(name)
	if err != nil {
		return err
	}
	if taken {
		return fmt.Errorf("the name %q is taken; pass another --name", name)
	}
	cited, err := w.PagesCited(a.Text)
	if err != nil {
		return err
	}
	if len(cited) == 0 {
		return errors.New("the answer cites no page of this wiki, so it can't be filed")
	}
	fm := struct {
		PageKind    string `yaml:"kind"`
		Description string `yaml:"description"`
		Parent      string `yaml:"parent"`
	}{kind, description, w.Link(cited[0])}
	return writePage(filepath.Join(w.Root, kind, name+".md"), fm, "# "+title+"\n\n"+a.Text)
}

func writePage(path string, frontmatter any, body string) error {
	content, err := pageContent(frontmatter, body)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, content, 0o644)
}

func pageContent(frontmatter any, body string) ([]byte, error) {
	fm, err := yaml.Marshal(frontmatter)
	if err != nil {
		return nil, err
	}
	return []byte("---\n" + string(fm) + "---\n\n" + body + "\n"), nil
}
