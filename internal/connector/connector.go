// Package connector holds the connector protocol v1 types (ADR 0006) and the
// built-in connectors. External connectors on PATH speak the same types as JSON.
package connector

import (
	"encoding/json"
	"slices"
)

// Protocol is the connector protocol version this CLI speaks.
const Protocol = 1

// Request is one message to a connector: describe, preview or pull.
type Request struct {
	Protocol int    `json:"protocol"`
	Message  string `json:"message"`
	Target   string `json:"target,omitempty"`
	// PullRecord is the connector's opaque state from the last pull, handed back unchanged.
	PullRecord json.RawMessage `json:"pull_record,omitempty"`
	// Dir is where pull writes changed files, as UTF-8, relative to the source's root.
	Dir string `json:"dir,omitempty"`
	// Delivery is set when the agent made the calls an earlier pull answered with.
	Delivery
}

// Call is one MCP tool call only the agent can make.
type Call struct {
	Tool      string          `json:"tool"`
	Arguments json.RawMessage `json:"arguments"`
}

// Round is one round of calls for the agent. Nothing about it is stored.
type Round struct {
	Calls []Call `json:"calls,omitempty"`
	// State is opaque to everyone but the connector. The agent hands it back with
	// the results, so a later round can build on an earlier one.
	State json.RawMessage `json:"state,omitempty"`
}

// Result is a call the agent made, with what the tool returned.
type Result struct {
	Call
	Result json.RawMessage `json:"result"`
}

// Delivery is what the agent hands back for a Round.
type Delivery struct {
	Results []Result        `json:"results,omitempty"`
	State   json.RawMessage `json:"state,omitempty"`
}

// Description answers describe.
type Description struct {
	Protocol   int    `json:"protocol"`
	SourceKind string `json:"kind"`
	Summary    string `json:"summary"`
}

// Preview answers preview: exactly the files a pull would write, and the source's
// title. A source only the agent can reach lists its first calls instead of files.
type Preview struct {
	Title string   `json:"title"`
	Files []string `json:"files"`
	Calls []Call   `json:"calls,omitempty"`
}

// Pull answers pull. Files are written into the request's Dir. When it has calls,
// the agent must make them first, and everything else in the answer is ignored.
type Pull struct {
	Round
	// Complete means Dir holds the source's whole content, so anything else is gone upstream.
	Complete bool `json:"complete"`
	// Deleted lists files gone upstream, when not Complete.
	Deleted    []string        `json:"deleted,omitempty"`
	PullRecord json.RawMessage `json:"pull_record"`
}

// Connector pulls one source kind.
type Connector interface {
	Describe() (Description, error)
	Preview(req Request) (Preview, error)
	Pull(req Request) (Pull, error)
}

// Approvable is a connector whose sources a person must approve on each machine
// before they run (ADR 0008).
type Approvable interface {
	// ApprovalText is what the person is shown: exactly what would run or be copied.
	// It's empty for a target that needs no approval.
	ApprovalText(target string) (string, error)
}

// scoped is an Approvable whose one approval covers more than the exact target.
type scoped interface {
	ApprovalScope(target string) (string, error)
}

// ApprovalScope is what a person's approval of a source covers: the exact
// target, unless the connector says otherwise.
func ApprovalScope(sourceKind, target string) (string, error) {
	if s, ok := builtins[sourceKind].(scoped); ok {
		return s.ApprovalScope(target)
	}
	return target, nil
}

// builtins are the built-in connectors by source kind, and sourceKinds the order
// to offer them in.
var builtins, sourceKinds = register(reportTools)

// register puts git first, as the one whose remote repos need no approval.
func register(tools []reportTool) (map[string]Connector, []string) {
	m := map[string]Connector{"git": &Git{}, "command": Command{}, "file": File{}, "url": URL{}}
	kinds := []string{"git", "command", "file", "url"}
	for _, t := range tools {
		m[t.kind] = report{t}
		kinds = append(kinds, t.kind)
	}
	return m, kinds
}

// SourceKinds lists the built-in source kinds, then those of the candidates on
// PATH. It runs none of them, so a candidate may still fail the handshake.
func SourceKinds() []string {
	kinds := slices.Clone(sourceKinds)
	for _, c := range candidates() {
		if !slices.Contains(kinds, c.kind) {
			kinds = append(kinds, c.kind)
		}
	}
	return kinds
}

// NeedsApproval reports whether a source needs an approval to run.
func NeedsApproval(sourceKind, target string) bool {
	a, ok := builtins[sourceKind].(Approvable)
	if !ok {
		return false
	}
	text, err := a.ApprovalText(target)
	return err != nil || text != ""
}

// Get returns the connector for a source kind: a built-in, or else the
// executable on PATH named for it, once it passes the handshake. A connector
// that's an io.Closer holds files until it's closed.
func Get(sourceKind string) (Connector, error) {
	if sourceKind == "git" {
		return &Git{}, nil // its own, as it keeps a clone from preview to pull
	}
	if c, ok := builtins[sourceKind]; ok {
		return c, nil
	}
	return findExternal(sourceKind)
}

// BuiltIn reports whether a source kind is built in.
func BuiltIn(sourceKind string) bool { return builtins[sourceKind] != nil }
