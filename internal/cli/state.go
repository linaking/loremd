package cli

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/linaking/loremd/internal/wiki"
	"github.com/spf13/cobra"
)

func stateCmd() *cobra.Command {
	var force, print bool
	cmd := &cobra.Command{
		Use:   "state [claim]",
		Short: "Record what you know as a stated claim, on the page where it belongs",
		Long: `Record what you know as a stated claim, on the page where it belongs.

The claim cites you, by git's user.name and user.email, and today's date. If you hedge,
as in "I think ...", it's marked uncertain.

When loremd runs the agent, it closes the session itself. In print mode the agent runs
loremd commit. An open session holds the wiki's lock. loremd commit --abort abandons it.` + agentHelp,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			w, err := resolve(cmd)
			if err != nil {
				return err
			}
			claim, err := arg(args, 0, "the claim", func() (string, error) { return askString("What do you know?", "") })
			if err != nil {
				return err
			}
			if claim = strings.TrimSpace(claim); claim == "" {
				return errors.New("the claim is empty")
			}
			cite, err := w.StatedBy(time.Now())
			if err != nil {
				return err
			}
			command, err := agentCommand(cmd, print)
			if err != nil {
				return err
			}
			input := fmt.Sprintf("# Stated claim\n\nThe wiki is at %s\n\nCitation: `%s`\n\n%s\n", visible(w.Root), cite, claim)
			doc, err := agentDocument(w, input, stateDoc)
			if err != nil {
				return err
			}
			if err := lock(cmd, w, "state", force); err != nil {
				return err
			}
			if err := openState(w, claim); err != nil {
				return errors.Join(err, w.Unlock())
			}
			if command == "" {
				_, err := io.WriteString(cmd.OutOrStdout(), doc)
				return err
			}
			return runSession(cmd, w, command, doc)
		},
	}
	cmd.Flags().BoolVar(&print, "print", false, "print the claim and instructions for the calling agent, even with an agent command configured")
	cmd.Flags().BoolVar(&force, "force", false, "remove another holder's lock first, printing whose it was")
	return cmd
}

// openState opens the session. It fails early on what loremd commit would refuse later.
func openState(w *wiki.Wiki, claim string) error {
	if err := w.CheckRaw(); err != nil {
		return err
	}
	return w.OpenSession(oneLine(claim), nil)
}
