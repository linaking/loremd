package cli

import (
	"fmt"
	"io"
	"os"
	"strings"

	"charm.land/lipgloss/v2"
	"charm.land/lipgloss/v2/table"
	"charm.land/lipgloss/v2/tree"
	"github.com/charmbracelet/colorprofile"
	"golang.org/x/term"
)

// The shared styles. Only the 16 ANSI colors, which work on light and dark, so the
// terminal is never asked for its background (ADR 0003).
var (
	boldStyle = lipgloss.NewStyle().Bold(true)
	goodStyle = lipgloss.NewStyle().Foreground(lipgloss.Green)
	warnStyle = lipgloss.NewStyle().Foreground(lipgloss.Yellow)
	badStyle  = lipgloss.NewStyle().Foreground(lipgloss.Red)
	cellStyle = lipgloss.NewStyle().Padding(0, 1)
	boxStyle  = cellStyle.Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Yellow)
)

// styled reports whether a person is reading w, and how wide their terminal is.
// Lip Gloss alone can't say: it knows nothing of agents, and CLICOLOR_FORCE and
// TTY_FORCE make it style a pipe.
func styled(w io.Writer) (width int, ok bool) {
	f, isFile := w.(*os.File)
	if !isFile || calledByAgent() || !term.IsTerminal(int(f.Fd())) {
		return 0, false
	}
	width, _, err := term.GetSize(int(f.Fd()))
	if err != nil || width <= 0 {
		width = 80
	}
	return width, true
}

// printStyled prints s to a terminal, in the colors it can show.
func printStyled(w io.Writer, s string) {
	cw := colorprofile.NewWriter(w, os.Environ())
	// colorprofile reads NO_COLOR as a boolean; any value counts (no-color.org).
	if os.Getenv("NO_COLOR") != "" && cw.Profile > colorprofile.ASCII {
		cw.Profile = colorprofile.ASCII
	}
	fmt.Fprintln(cw, s)
}

// printTable prints a table no wider than the terminal, wrapping long values.
func printTable(w io.Writer, width int, headers []string, rows [][]string) {
	t := table.New().Headers(headers...).Rows(rows...).Width(width).FitContent().
		StyleFunc(func(row, _ int) lipgloss.Style {
			if row == table.HeaderRow {
				return cellStyle.Bold(true)
			}
			return cellStyle
		})
	printStyled(w, t.String())
}

// previewLimit is how many files add shows a person before counting the rest.
const previewLimit = 20

// fileTree draws slash-separated paths as a tree under title, up to previewLimit of them.
func fileTree(title string, files []string) string {
	root := tree.Root(title)
	dirs := map[string]*tree.Tree{}
	shown := files[:min(len(files), previewLimit)]
	for _, f := range shown {
		parts := strings.Split(f, "/")
		parent, path := root, ""
		for _, dir := range parts[:len(parts)-1] {
			path += dir + "/"
			if dirs[path] == nil {
				dirs[path] = tree.Root(visible(dir) + "/")
				parent.Child(dirs[path])
			}
			parent = dirs[path]
		}
		parent.Child(visible(parts[len(parts)-1]))
	}
	if more := len(files) - len(shown); more > 0 {
		root.Child(fmt.Sprintf("… and %d more file(s)", more))
	}
	return root.String()
}
