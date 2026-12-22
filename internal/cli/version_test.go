package cli

import "testing"

func TestVersionString(t *testing.T) {
	saved := version
	t.Cleanup(func() { version = saved })

	version = "v1.2.0"
	if got := versionString(); got != "v1.2.0" {
		t.Errorf("stamped: got %q, want v1.2.0", got)
	}

	version = ""
	if got := versionString(); got == "" {
		t.Error("unstamped: got empty version, want a build-info version or dev")
	}
}
