package cli_test

import (
	"os"
	"testing"

	"github.com/linaking/loremd/internal/cli"
)

// TestMain lets a test re-run this binary as loremd itself, for tests that
// need a real process (TestAddAtSilentTerminal runs it under a pseudo-terminal).
func TestMain(m *testing.M) {
	if os.Getenv("LOREMD_TEST_AS_CLI") == "1" {
		root := cli.NewRoot()
		root.SetArgs(os.Args[1:])
		if err := root.Execute(); err != nil {
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}
