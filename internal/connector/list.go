package connector

import (
	"errors"
	"fmt"
)

// builtInOrigin is where a built-in connector comes from, in place of a path.
const builtInOrigin = "built-in"

// Listed is one connector on this machine, usable or not.
type Listed struct {
	SourceKind string
	Origin     string // built-in, or the executable's path
	Protocol   int    // 0 when it reported none
	Status     string // ok, rejected: <reason>, or shadowed by <origin>
}

// List lists the built-in connectors, then every candidate on PATH. It does the
// handshake with each one that isn't shadowed.
func List() []Listed {
	var list []Listed
	for _, kind := range sourceKinds {
		list = append(list, Listed{kind, builtInOrigin, Protocol, "ok"})
	}
	for _, c := range candidates() {
		l := Listed{SourceKind: c.kind, Origin: c.path}
		if c.winner != c.path {
			l.Status = "shadowed by " + c.winner
		} else {
			l.Protocol, l.Status = check(c.kind)
		}
		list = append(list, l)
	}
	return list
}

// check does the handshake for a source kind, and says how it went without
// quoting anything the candidate printed.
func check(kind string) (protocol int, status string) {
	_, err := Get(kind)
	var version versionError
	var f failure
	switch {
	case err == nil:
		return Protocol, "ok"
	case errors.As(err, &version):
		return int(version), fmt.Sprintf("rejected: unsupported protocol version (this loremd supports %d)", Protocol)
	case errors.As(err, &f):
		return 0, "rejected: " + f.reason
	}
	return 0, "rejected: " + reasonCantRun // it left PATH since it was found
}
