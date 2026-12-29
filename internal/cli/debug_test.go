package cli_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/linaking/loremd/v2/internal/cli"
)

func TestDebugFlag(t *testing.T) {
	runSplit := func(args ...string) (string, string) {
		t.Helper()
		env(t)
		var out, errOut bytes.Buffer
		root := cli.NewRoot()
		root.SetArgs(args)
		root.SetOut(&out)
		root.SetErr(&errOut)
		if err := root.Execute(); err != nil {
			t.Fatalf("loremd %s: %v\n%s", strings.Join(args, " "), err, errOut.String())
		}
		return out.String(), errOut.String()
	}

	out, errOut := runSplit("init", "w", "--name", "w")
	if errOut != "" {
		t.Errorf("without --debug, stderr = %q, want nothing", errOut)
	}
	dOut, dErr := runSplit("--debug", "init", "w", "--name", "w")
	// The path differs per temp dir, so compare with it cut out.
	if strings.SplitN(out, " at ", 2)[0] != strings.SplitN(dOut, " at ", 2)[0] {
		t.Errorf("stdout changed with --debug:\n%q\n%q", out, dOut)
	}
	if !strings.Contains(dErr, "level=DEBUG msg=exec") || !strings.Contains(dErr, "exit=0") {
		t.Errorf("with --debug, stderr has no exec line:\n%s", dErr)
	}
}
