// Package cli is loremd's command tree.
package cli

import (
	"errors"
	"fmt"
	"github.com/linaking/loremd/v2/internal/ops"
	"github.com/linaking/loremd/v2/internal/tui"
	"log/slog"
	"path/filepath"
	"runtime/debug"

	"github.com/linaking/loremd/v2/internal/wiki"
	"github.com/spf13/cobra"
)

// version is the release tag, stamped by the release workflow with -X.
var version string

// versionString is the stamped tag, else the module version Go recorded
// (set by go install), else "dev".
func versionString() string {
	if version != "" {
		return version
	}
	if bi, ok := debug.ReadBuildInfo(); ok && bi.Main.Version != "" && bi.Main.Version != "(devel)" {
		return bi.Main.Version
	}
	return "dev"
}

// NewRoot builds the loremd command tree.
func NewRoot() *cobra.Command {
	root := &cobra.Command{
		Use:          "loremd",
		Short:        "An LLM-written wiki of your domain, where every claim cites its source",
		SilenceUsage: true,
		Version:      versionString(),
		Args:         cobra.NoArgs,
		RunE:         runApp,
	}
	root.SetVersionTemplate("loremd {{.Version}}\n")
	root.PersistentFlags().String("wiki", "", "wiki to act on, by name or path")
	root.PersistentFlags().Bool("debug", false, "log what loremd does to stderr, for bug reports")
	root.PersistentPreRun = func(cmd *cobra.Command, args []string) {
		h := slog.DiscardHandler
		if on, _ := cmd.Flags().GetBool("debug"); on {
			h = slog.NewTextHandler(cmd.ErrOrStderr(), &slog.HandlerOptions{Level: slog.LevelDebug})
		}
		slog.SetDefault(slog.New(h))
	}
	root.AddCommand(initCmd(), addCmd(), pullCmd(), ingestCmd(), queryCmd(), fetchCmd(), fileCmd(), stateCmd(), sourcesCmd(), renameCmd(), connectorsCmd(), schemaCmd(), wikiCmd(), lintCmd(), commitCmd(), todoCmd(), skillCmd())
	return root
}

// runApp opens the terminal app for a person at a terminal (ADR 0017). Anyone
// else gets the help that loremd alone has always printed.
func runApp(cmd *cobra.Command, args []string) error {
	if !appCanOpen() {
		return cmd.Help()
	}
	w, err := resolve(cmd)
	if err != nil {
		return err
	}
	return openApp(cmd, w, tui.Start{})
}

// appCanOpen reports whether a command may open the terminal app: for a person, and
// not one who asked for plain prompts (ADR 0017).
func appCanOpen() bool { return person() && !accessible() }

func openApp(cmd *cobra.Command, w *wiki.Wiki, start tui.Start) error {
	name := filepath.Base(w.Root)
	if uc, err := wiki.LoadUserConfig(); err == nil {
		for n := range uc.Wikis {
			if named, err := uc.Open(n); err == nil && named.Root == w.Root {
				name = n
				break
			}
		}
	}
	return tui.Run(w, name, appCommands(cmd, w), start)
}

// resolve finds the wiki a command acts on. At a terminal, when nothing
// resolves, it offers a picker over the named wikis.
func resolve(cmd *cobra.Command) (*wiki.Wiki, error) {
	flag, _ := cmd.Flags().GetString("wiki")
	w, err := wiki.Resolve(flag)
	if err == nil {
		slog.Debug("resolved wiki", "root", w.Root)
	}
	if !errors.Is(err, wiki.ErrNoWiki) || !interactive() {
		return w, err
	}
	uc, ucErr := wiki.LoadUserConfig()
	if ucErr != nil || len(uc.Wikis) == 0 {
		return nil, err
	}
	name, err := pickWiki(uc, "Which wiki?")()
	if err != nil {
		return nil, err
	}
	w, err = uc.Open(name)
	if err == nil {
		slog.Debug("resolved wiki", "root", w.Root)
	}
	return w, err
}

func schemaCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "schema",
		Short: "Print the page kinds and schema.md",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			w, err := resolve(cmd)
			if err != nil {
				return err
			}
			s, err := w.Schema()
			if err != nil {
				return err
			}
			fmt.Fprint(cmd.OutOrStdout(), s)
			return nil
		},
	}
}

func initCmd() *cobra.Command {
	var name string
	var makeDefault bool
	cmd := &cobra.Command{
		Use:   "init [dir]",
		Short: "Start a wiki, optionally as the default",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var dir string
			var err error
			switch {
			case len(args) == 1:
				dir = args[0]
			case interactive():
				if dir, err = askString("Where should the wiki live?", "."); err != nil {
					return err
				}
			default:
				return missing("the wiki's directory")
			}
			abs, err := wiki.Abs(dir)
			if err != nil {
				return err
			}
			if !cmd.Flags().Changed("name") {
				name = filepath.Base(abs)
				if interactive() {
					if name, err = askString("Name for this wiki", name); err != nil {
						return err
					}
				}
			}
			if !cmd.Flags().Changed("default") && interactive() {
				if makeDefault, err = askConfirm("Make it the default wiki?"); err != nil {
					return err
				}
			}

			w, ignored, err := ops.Init(abs, name, makeDefault)
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Started wiki %s at %s\n", name, w.Root)
			if ignored {
				fmt.Fprintln(cmd.OutOrStdout(), "The enclosing repo ignores that folder, so the project won't track the wiki; it has a git repo of its own.")
			}
			if makeDefault {
				fmt.Fprintf(cmd.OutOrStdout(), "It's now the default wiki.\n")
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&name, "name", "", "name for the wiki in your user config (default: the directory name)")
	cmd.Flags().BoolVar(&makeDefault, "default", false, "make it the default wiki")
	return cmd
}
