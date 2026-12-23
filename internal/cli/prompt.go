package cli

import (
	"fmt"
	"io"
	"os"
	"os/signal"
	"slices"

	"charm.land/huh/v2"
	"golang.org/x/term"
)

// Every command prompts for missing arguments at a terminal, and runs
// non-interactively when given all of them (principle 9). These helpers
// are the shared shape the other commands reuse.

func interactive() bool {
	return term.IsTerminal(int(os.Stdin.Fd())) && term.IsTerminal(int(os.Stdout.Fd()))
}

// person reports whether there's someone to offer an optional choice to. An agent
// can have a terminal too (ADR 0004).
func person() bool { return interactive() && !calledByAgent() }

// missing is the error for a required argument when there's no terminal to ask at.
func missing(what string) error {
	return fmt.Errorf("missing %s (no terminal to prompt at)", what)
}

// pickerHeight is a picker's height in lines, title included, however many options it has.
const pickerHeight = 10

// accessible reports whether prompts are plain lines of text, for a screen reader.
// Huh chooses that for a dumb terminal itself.
func accessible() bool {
	return os.Getenv("ACCESSIBLE") != "" || os.Getenv("TERM") == "dumb"
}

// question is one page of a form. It's left out while hide, if set, returns true.
type question struct {
	field huh.Field
	hide  func() bool
}

func (q question) hidden() bool { return q.hide != nil && q.hide() }

// ask asks questions as one form, so the person can go back and change an answer.
func ask(questions ...question) error {
	if accessible() {
		// Huh's accessible forms ask hidden questions too, so ask one at a time.
		for _, q := range questions {
			if q.hidden() {
				continue
			}
			if err := askAccessible(q.field); err != nil {
				return err
			}
		}
		return nil
	}
	if !slices.ContainsFunc(questions, func(q question) bool { return !q.hidden() }) {
		return nil
	}
	groups := make([]*huh.Group, len(questions))
	for i, q := range questions {
		groups[i] = huh.NewGroup(q.field).WithHideFunc(q.hidden)
	}
	return huh.NewForm(groups...).Run()
}

// askAccessible turns Ctrl+C and the end of input into huh.ErrUserAborted. Huh would
// let the first kill loremd with the wiki locked, and take the second for the default.
func askAccessible(field huh.Field) error {
	interrupted := make(chan os.Signal, 1)
	signal.Notify(interrupted, os.Interrupt)
	defer signal.Stop(interrupted)
	in := &endReader{Reader: os.Stdin}
	done := make(chan error, 1)
	go func() {
		err := huh.NewForm(huh.NewGroup(field)).WithAccessible(true).WithInput(in).Run()
		if in.ended {
			err = huh.ErrUserAborted
		}
		done <- err
	}()
	select {
	case err := <-done:
		return err
	case <-interrupted:
		return huh.ErrUserAborted
	}
}

// endReader remembers whether its input ended.
type endReader struct {
	io.Reader
	ended bool
}

func (r *endReader) Read(p []byte) (int, error) {
	n, err := r.Reader.Read(p)
	r.ended = r.ended || err != nil
	return n, err
}

// input is a one-line field that starts as *v.
func input(title string, v *string) *huh.Input {
	if accessible() && *v != "" {
		title += " [" + *v + "]" // Huh takes an empty answer as the default, without showing it
	}
	return huh.NewInput().Title(title).Value(v)
}

func picker(title string, options []string, v *string) *huh.Select[string] {
	return huh.NewSelect[string]().Title(title).Options(huh.NewOptions(options...)...).Height(pickerHeight).Value(v)
}

func askString(title, def string) (string, error) {
	v := def
	err := ask(question{field: input(title, &v)})
	return v, err
}

// askText asks for text that can have several lines.
func askText(title string) (string, error) {
	var v string
	err := ask(question{field: huh.NewText().Title(title).Value(&v)})
	return v, err
}

func askConfirm(title string) (bool, error) {
	var v bool
	err := ask(question{field: huh.NewConfirm().Title(title).Value(&v)})
	return v, err
}

func askSelect(title string, options []string) (string, error) {
	var v string
	err := ask(question{field: picker(title, options, &v)})
	return v, err
}

// askMultiSelect returns the indexes of the options picked, in order.
func askMultiSelect(title string, options []string) ([]int, error) {
	opts := make([]huh.Option[int], len(options))
	for i, o := range options {
		opts[i] = huh.NewOption(o, i)
	}
	var v []int
	err := ask(question{field: huh.NewMultiSelect[int]().Title(title).Options(opts...).Height(pickerHeight).Value(&v)})
	return v, err
}
