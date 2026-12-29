package cli_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/linaking/loremd/v2/internal/cli"
)

// TestMain lets a test re-run this binary as loremd itself, for tests that
// need a real process (TestAddAtSilentTerminal runs it under a pseudo-terminal).
//
// It also lets this binary be the fixture connector, under that name on PATH.
func TestMain(m *testing.M) {
	if filepath.Base(os.Args[0]) == fixtureName {
		if err := runFixture(); err != nil {
			os.Exit(1)
		}
		os.Exit(0)
	}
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
