// Package connector holds the connector protocol v1 types (ADR 0006) and the
// built-in connectors. External connectors on PATH speak the same types as JSON.
package connector

import (
	"encoding/json"
	"fmt"
	"maps"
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
}

// Description answers describe.
type Description struct {
	Protocol   int    `json:"protocol"`
	SourceKind string `json:"kind"`
	Summary    string `json:"summary"`
}

// Preview answers preview: exactly the files a pull would write, and the source's title.
type Preview struct {
	Title string   `json:"title"`
	Files []string `json:"files"`
}

// Pull answers pull. Files are written into the request's Dir.
type Pull struct {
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

// builtins are the built-in connectors by source kind.
var builtins = map[string]Connector{"git": Git{}}

// SourceKinds lists the built-in source kinds.
func SourceKinds() []string { return slices.Sorted(maps.Keys(builtins)) }

// Get returns the connector for a source kind.
func Get(sourceKind string) (Connector, error) {
	if c, ok := builtins[sourceKind]; ok {
		return c, nil
	}
	return nil, fmt.Errorf("no connector for source kind %q", sourceKind)
}
