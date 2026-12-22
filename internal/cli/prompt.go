package cli

import (
	"fmt"
	"os"

	"github.com/charmbracelet/huh"
	"golang.org/x/term"
)

// Every command prompts for missing arguments at a terminal, and runs
// non-interactively when given all of them (principle 9). These helpers
// are the shared shape the other commands reuse.

func interactive() bool {
	return term.IsTerminal(int(os.Stdin.Fd())) && term.IsTerminal(int(os.Stdout.Fd()))
}

// missing is the error for a required argument when there's no terminal to ask at.
func missing(what string) error {
	return fmt.Errorf("missing %s (no terminal to prompt at)", what)
}

func askString(title, def string) (string, error) {
	v := def
	err := huh.NewInput().Title(title).Value(&v).Run()
	return v, err
}

func askConfirm(title string) (bool, error) {
	var v bool
	err := huh.NewConfirm().Title(title).Value(&v).Run()
	return v, err
}

func askSelect(title string, options []string) (string, error) {
	var v string
	err := huh.NewSelect[string]().Title(title).Options(huh.NewOptions(options...)...).Value(&v).Run()
	return v, err
}
