package connector

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

// script puts a shell connector for kind in its own directory at the front of PATH.
func script(t *testing.T, kind, body string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, prefix+kind)
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return path
}

func TestHandshake(t *testing.T) {
	old := describeTimeout
	t.Cleanup(func() { describeTimeout = old })

	for name, tc := range map[string]struct{ body, want string }{
		"accepted":            {`echo '{"protocol":1,"kind":"x","summary":"s"}'`, ""},
		"unsupported version": {`echo '{"protocol":2}'`, "protocol version 2"},
		"no version":          {`echo '{}'`, "isn't valid"},
		"not JSON":            {`echo 'token=s3cret'`, "isn't valid"},
		"wrong type":          {`echo '{"protocol":"s3cret"}'`, "isn't valid"},
		"two answers":         {`echo '{"protocol":1}{"protocol":1}'`, "isn't valid"},
		"fails":               {`echo '{"protocol":1}'; echo s3cret >&2; exit 3`, "exit status 3"},
		"own error":           {`echo '{"error":"no config"}'; exit 1`, "no config"},
		"hangs":               {`exec sleep 60`, "didn't answer within"},
		"child holds stdout":  {`sleep 60 & exit 0`, "didn't answer within"},
	} {
		t.Run(name, func(t *testing.T) {
			describeTimeout = 5 * time.Second
			if strings.Contains(tc.want, "didn't answer") {
				describeTimeout = 300 * time.Millisecond
			}
			path := script(t, "x", tc.body)
			c, err := Get("x")
			if tc.want == "" {
				if err != nil {
					t.Fatal(err)
				}
				if d, _ := c.Describe(); d.Summary != "s" {
					t.Errorf("described as %+v", d)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), path) {
				t.Fatalf("want an error with %q naming %s, got %v", tc.want, path, err)
			}
			if strings.Contains(err.Error(), "s3cret") {
				t.Errorf("the candidate's output leaked: %v", err)
			}
		})
	}

	t.Run("can't be run", func(t *testing.T) {
		path := script(t, "x", "")
		if err := os.WriteFile(path, []byte("#!/no/such/interpreter\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		if _, err := Get("x"); err == nil || !strings.Contains(err.Error(), "can't be run") {
			t.Fatalf("got %v", err)
		}
	})
}

func TestBuiltInsWinAndKindsNeverNamePaths(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "ran")
	path := script(t, "git", "touch "+marker+`; echo '{"protocol":1}'`)
	if c, err := Get("git"); err != nil || reflect.TypeOf(c) != reflect.TypeOf(&Git{}) {
		t.Fatalf("got %T, %v", c, err)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("the shadowed executable was run")
	}
	for _, kind := range []string{"", "../x", "x/../../" + filepath.Base(path), "-x", "nope"} {
		if _, err := Get(kind); err == nil {
			t.Errorf("source kind %q was accepted", kind)
		}
	}
}

func TestSourceKindsListsCandidatesOnce(t *testing.T) {
	t.Setenv("PATH", "")
	script(t, "zeta", "")
	script(t, "zeta", "")
	script(t, "git", "")
	if err := os.Chmod(script(t, "plain", ""), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := SourceKinds(); !slices.Equal(got, []string{"git", "command", "file", "url", "graphify", "zeta"}) {
		t.Errorf("got %v", got)
	}
}

func TestInvalidAnswersAreRejected(t *testing.T) {
	for _, answer := range []string{`{}`, `null`, `{"calls":[{"arguments":{}}]}`} {
		script(t, "x", `read -r req; case "$req" in *describe*) echo '{"protocol":1}';; *) echo '`+answer+`';; esac`)
		c, err := Get("x")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := c.Pull(Request{Protocol: 1, Message: "pull"}); err == nil {
			t.Errorf("pull accepted %s", answer)
		}
		if _, err := c.Preview(Request{Protocol: 1, Message: "preview"}); err == nil {
			t.Errorf("preview accepted %s", answer)
		}
	}
}
