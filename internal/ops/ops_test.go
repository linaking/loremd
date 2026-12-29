package ops_test

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

// The package's promise to any front end, checked on its source.
func TestNeverPromptsPrintsOrApproves(t *testing.T) {
	banned := regexp.MustCompile(`charm\.land|golang\.org/x/term|spf13/cobra|internal/cli|os\.Std(in|out|err)|fmt\.Print|log\.Print|\.Approve\(`)
	files, err := filepath.Glob("*.go")
	if err != nil || len(files) < 2 {
		t.Fatal(files, err)
	}
	for _, f := range files {
		if f == "ops_test.go" {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if m := banned.Find(b); m != nil {
			t.Errorf("%s uses %s", f, m)
		}
	}
}
