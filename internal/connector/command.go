package connector

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"
)

// Command is the built-in command connector. Its target is a shell command, and
// its content is that command's standard output, as one file.
//
// It runs in the user's home directory, never in the wiki: a command such as
// "make docs" would otherwise run whatever a teammate last pushed to the wiki,
// which the person who approved it never saw (ADR 0008).
type Command struct{}

// commandOutput is the one raw file a command source has.
const commandOutput = "output.txt"

// noRecord is the pull record of a connector that returns its whole content every pull.
var noRecord = json.RawMessage("{}")

func (Command) Describe() (Description, error) {
	return Description{Protocol: Protocol, SourceKind: "command", Summary: "A shell command, run in your home directory, whose output is the content"}, nil
}

// ApprovalText is the exact command.
func (Command) ApprovalText(target string) (string, error) {
	if strings.TrimSpace(target) == "" {
		return "", errors.New("the command is empty")
	}
	return target, nil
}

// Preview doesn't run the command: nobody may have approved it yet.
func (c Command) Preview(req Request) (Preview, error) {
	if _, err := c.ApprovalText(req.Target); err != nil {
		return Preview{}, err
	}
	return Preview{Title: commandTitle(req.Target), Files: []string{commandOutput}}, nil
}

func (c Command) Pull(req Request) (Pull, error) {
	if _, err := c.ApprovalText(req.Target); err != nil {
		return Pull{}, err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return Pull{}, err
	}
	var stderr bytes.Buffer
	cmd := exec.Command("sh", "-c", req.Target)
	cmd.Dir, cmd.Stderr = home, &stderr
	start := time.Now()
	out, err := cmd.Output()
	slog.Debug("exec", "argv", cmd.Args, "dir", cmd.Dir, "exit", cmd.ProcessState.ExitCode(), "took", time.Since(start), "err", err)
	if err != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return Pull{}, fmt.Errorf("the command failed: %w: %s", err, msg)
		}
		return Pull{}, fmt.Errorf("the command failed: %w", err)
	}
	if !utf8.Valid(out) {
		return Pull{}, errors.New("the command's output isn't UTF-8 text")
	}
	return Pull{Complete: true, PullRecord: noRecord}, os.WriteFile(filepath.Join(req.Dir, commandOutput), out, 0o644)
}

// commandTitle is the command without the characters a page name can't hold,
// cut to a readable length.
func commandTitle(command string) string {
	words := strings.FieldsFunc(command, func(r rune) bool {
		return r <= ' ' || strings.ContainsRune(`/\:[]#^|"'`, r)
	})
	title := []rune(strings.TrimLeft(strings.Join(words, " "), ". "))
	if len(title) > 60 {
		title = title[:60]
	}
	return strings.TrimSpace(string(title))
}
