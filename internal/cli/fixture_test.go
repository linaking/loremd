package cli_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/linaking/loremd/v2/internal/connector"
)

// The fixture connector stands in for one that reaches its source through MCP.
// It's this test binary, linked onto PATH under fixtureName. Its source is a
// search: round one searches, round two reads what the search found, and only
// then are there files. fakeMCP plays the agent and its MCP server.
const fixtureName = "loremd-connector-fixture"

type fixtureHit struct {
	ID      string `json:"id"`
	Version int    `json:"version"`
}

// runFixture answers one message and logs it to $FIXTURE_LOG, one line per process.
func runFixture() error {
	var req connector.Request
	if err := json.NewDecoder(os.Stdin).Decode(&req); err != nil {
		return err
	}
	log, err := os.OpenFile(os.Getenv("FIXTURE_LOG"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	fmt.Fprintln(log, req.Message)
	log.Close()

	answer := func(v any) error { return json.NewEncoder(os.Stdout).Encode(v) }
	raw := func(v any) json.RawMessage { b, _ := json.Marshal(v); return b }
	search := []connector.Call{{Tool: "mcp__docs__search", Arguments: raw(map[string]string{"query": req.Target})}}
	switch {
	case req.Message == "describe":
		return answer(connector.Description{Protocol: 1, SourceKind: "fixture", Summary: "A search"})
	case req.Message == "preview":
		return answer(connector.Preview{Title: req.Target, Calls: search})
	case len(req.Results) == 0:
		return answer(connector.Pull{Round: connector.Round{Calls: search}})
	case req.Results[0].Tool == "mcp__docs__search":
		if string(req.Results[0].Result) == string(req.PullRecord) {
			return answer(connector.Pull{PullRecord: req.PullRecord})
		}
		var hits []fixtureHit
		if err := json.Unmarshal(req.Results[0].Result, &hits); err != nil {
			return answer(map[string]string{"error": "the search result isn't a list of hits"})
		}
		round := connector.Round{State: req.Results[0].Result}
		for _, h := range hits {
			round.Calls = append(round.Calls, connector.Call{Tool: "mcp__docs__read", Arguments: raw(map[string]string{"id": h.ID})})
		}
		return answer(connector.Pull{Round: round})
	}
	for _, r := range req.Results {
		var args struct{ ID string }
		var text string
		if err := json.Unmarshal(r.Arguments, &args); err != nil {
			return err
		}
		if err := json.Unmarshal(r.Result, &text); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(req.Dir, args.ID+".md"), []byte(text), 0o644); err != nil {
			return err
		}
	}
	// The versions came from round one, so the record depends on State surviving.
	return answer(connector.Pull{Complete: true, PullRecord: req.State})
}

// installFixture puts the fixture connector on PATH and returns its log's path.
func installFixture(t *testing.T) string {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.Symlink(self, filepath.Join(dir, fixtureName)); err != nil {
		t.Fatal(err)
	}
	onPath(t, dir)
	log := filepath.Join(t.TempDir(), "log")
	t.Setenv("FIXTURE_LOG", log)
	return log
}

func onPath(t *testing.T, dir string) {
	t.Helper()
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

type waiting struct {
	Source string           `json:"source"`
	Calls  []connector.Call `json:"calls"`
	State  json.RawMessage  `json:"state"`
}

// fakeMCP makes the calls in one waiting source of loremd's output, against docs
// (id to text), and returns the delivery an agent would pipe back.
func fakeMCP(t *testing.T, out string, version int, docs map[string]string) string {
	t.Helper()
	var ws []waiting
	if err := json.Unmarshal([]byte(out), &ws); err != nil || len(ws) != 1 {
		t.Fatalf("want one waiting source as JSON, got %v:\n%s", err, out)
	}
	var results []map[string]any
	for _, c := range ws[0].Calls {
		var args struct{ Query, ID string }
		if err := json.Unmarshal(c.Arguments, &args); err != nil {
			t.Fatal(err)
		}
		var result any
		switch c.Tool {
		case "mcp__docs__search":
			hits := []fixtureHit{}
			for id := range docs {
				if strings.Contains(id, args.Query) {
					hits = append(hits, fixtureHit{id, version})
				}
			}
			result = hits
		case "mcp__docs__read":
			result = docs[args.ID]
		default:
			t.Fatalf("unknown tool %q", c.Tool)
		}
		results = append(results, map[string]any{"tool": c.Tool, "arguments": c.Arguments, "result": result})
	}
	d := map[string]any{"results": results}
	if ws[0].State != nil {
		d["state"] = ws[0].State
	}
	b, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
