package connector

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// prefix names a connector's executable: loremd-connector-<kind>.
const prefix = "loremd-connector-"

// describeTimeout is how long a candidate has to answer describe.
var describeTimeout = 5 * time.Second

// kindRE keeps a source kind from a summary page, which a teammate's push can
// bring, from naming a path instead of an executable on PATH.
var kindRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// external is a connector executable that passed the handshake. Each message
// runs it once. It inherits the environment, which is where its credentials are.
type external struct {
	path string
	desc Description
}

// candidate is an executable on PATH named like a connector.
type candidate struct {
	kind, path string
	// winner is what the source kind resolves to: path itself, unless it's shadowed.
	winner string
}

// candidates lists the executables on PATH named like connectors, without running
// any: sorted by source kind, then in PATH order.
func candidates() []candidate {
	var found []candidate
	seen := map[string]bool{} // PATH can name a directory twice
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		if dir == "" {
			dir = "." // as exec.LookPath reads it
		}
		entries, _ := os.ReadDir(dir) // a PATH entry that can't be read holds no connectors
		for _, e := range entries {
			kind, ok := strings.CutPrefix(e.Name(), prefix)
			path := filepath.Join(dir, e.Name())
			if !ok || !kindRE.MatchString(kind) || seen[path] {
				continue
			}
			seen[path] = true
			if _, err := exec.LookPath(dir + string(filepath.Separator) + e.Name()); err != nil {
				continue // not executable
			}
			winner := builtInOrigin
			if !BuiltIn(kind) {
				winner, _ = exec.LookPath(e.Name()) // still names the path on exec.ErrDot
			}
			found = append(found, candidate{kind, path, winner})
		}
	}
	slices.SortStableFunc(found, func(a, b candidate) int { return strings.Compare(a.kind, b.kind) })
	return found
}

// findExternal finds a source kind's executable on PATH and does the handshake:
// it's a connector only if it describes itself in a protocol version this CLI speaks.
func findExternal(sourceKind string) (Connector, error) {
	if !kindRE.MatchString(sourceKind) {
		return nil, fmt.Errorf("%q isn't a source kind", sourceKind)
	}
	path, err := exec.LookPath(prefix + sourceKind)
	if errors.Is(err, exec.ErrDot) {
		return nil, unusable(path, failure{reasonCantRun, errors.New("it can't be run: its directory on PATH is relative")})
	}
	if err != nil {
		return nil, fmt.Errorf("no connector for source kind %q: it isn't built in, and there's no %s on PATH", sourceKind, prefix+sourceKind)
	}
	e := external{path: path}
	ctx, cancel := context.WithTimeout(context.Background(), describeTimeout)
	defer cancel()
	err = e.call(ctx, Request{Protocol: Protocol, Message: "describe"}, &e.desc)
	switch {
	case ctx.Err() != nil:
		err = failure{fmt.Sprintf("no answer within %s", describeTimeout), fmt.Errorf("it didn't answer within %s", describeTimeout)}
	case err == nil && e.desc.Protocol == 0:
		err = errInvalid
	case err == nil && e.desc.Protocol != Protocol:
		err = versionError(e.desc.Protocol)
	}
	if err != nil {
		return nil, unusable(path, err)
	}
	return e, nil
}

func unusable(path string, err error) error {
	return fmt.Errorf("%s can't be used as a connector: %w", path, err)
}

// failure is why a call failed. Its text can quote the "error" a connector answers
// with; reason never holds anything the connector printed.
type failure struct {
	reason string
	error
}

const (
	reasonCantRun = "can't be run"
	reasonExit    = "exited with an error"
	reasonInvalid = "invalid answer"
)

var errInvalid = failure{reasonInvalid, errors.New("its answer isn't valid")}

// versionError is the protocol version a candidate speaks, when it isn't Protocol.
type versionError int

func (v versionError) Error() string {
	return fmt.Sprintf("it speaks protocol version %d, and this loremd supports %d", int(v), Protocol)
}

// call runs the executable once with req on stdin and reads its answer from stdout.
//
// Its raw output never reaches an error, since it could hold credentials: failures
// are in the CLI's own words, plus the "error" a connector deliberately answers with.
func (e external) call(ctx context.Context, req Request, answer any) error {
	in, err := json.Marshal(req)
	if err != nil {
		return err
	}
	var out bytes.Buffer
	cmd := exec.CommandContext(ctx, e.path)
	cmd.Stdin, cmd.Stdout = bytes.NewReader(in), &out
	// Don't wait forever on a process the connector left holding its stdout.
	cmd.WaitDelay = time.Second
	start := time.Now()
	runErr := cmd.Run()
	slog.Debug("exec", "argv", cmd.Args, "dir", cmd.Dir, "exit", cmd.ProcessState.ExitCode(), "took", time.Since(start), "err", runErr)

	var said struct {
		Error string `json:"error"`
	}
	parseErr := json.Unmarshal(out.Bytes(), &said)
	var exit *exec.ExitError
	exited := errors.As(runErr, &exit)
	switch {
	case parseErr == nil && said.Error != "":
		reason := reasonInvalid
		if exited {
			reason = reasonExit
		}
		return failure{reason, errors.New(said.Error)}
	case exited:
		return failure{reasonExit, fmt.Errorf("it failed (%s) without saying why in its answer; its other output isn't shown, since it could hold credentials", exit)}
	case errors.Is(runErr, exec.ErrWaitDelay):
		return failure{reasonInvalid, errors.New("it exited but left a process holding its output open")}
	case runErr != nil:
		return failure{reasonCantRun, fmt.Errorf("it can't be run: %w", runErr)}
	case parseErr != nil || json.Unmarshal(out.Bytes(), answer) != nil:
		return errInvalid
	}
	return nil
}

// ask is call for the messages after the handshake, naming the executable in errors.
func (e external) ask(req Request, answer any) error {
	if err := e.call(context.Background(), req, answer); err != nil {
		return e.wrap(err)
	}
	return nil
}

func (e external) wrap(err error) error { return fmt.Errorf("%s: %w", filepath.Base(e.path), err) }

func (e external) Describe() (Description, error) { return e.desc, nil }

func (e external) Preview(req Request) (Preview, error) {
	var p Preview
	if err := e.ask(req, &p); err != nil {
		return Preview{}, err
	}
	if p.Title == "" && p.Files == nil && p.Calls == nil {
		return Preview{}, e.wrap(errInvalid)
	}
	return p, e.checkCalls(p.Calls)
}

func (e external) Pull(req Request) (Pull, error) {
	var p Pull
	if err := e.ask(req, &p); err != nil {
		return Pull{}, err
	}
	// An answer that says nothing, like {}, would otherwise pass for "nothing
	// changed" and wipe the pull record.
	if !p.Complete && p.PullRecord == nil && len(p.Calls) == 0 {
		return Pull{}, e.wrap(errInvalid)
	}
	return p, e.checkCalls(p.Calls)
}

// checkCalls checks every call names its tool, and fills in missing arguments.
func (e external) checkCalls(calls []Call) error {
	for i := range calls {
		if calls[i].Tool == "" {
			return e.wrap(errInvalid)
		}
		if calls[i].Arguments == nil {
			calls[i].Arguments = json.RawMessage("{}")
		}
	}
	return nil
}
