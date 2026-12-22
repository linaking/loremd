package connector

import "testing"

func TestSplitTargetAndTitle(t *testing.T) {
	for _, tc := range []struct{ target, repo, path, title string }{
		{"https://github.com/org/payments.git//docs/adr", "https://github.com/org/payments.git", "docs/adr", "payments docs adr"},
		{"https://github.com/org/payments", "https://github.com/org/payments", "", "payments"},
		{"git@github.com:org/payments.git//README.md/", "git@github.com:org/payments.git", "README.md", "payments README.md"},
		{"/srv/repos/notes//guide", "/srv/repos/notes", "guide", "notes guide"},
		{"file:///srv/repos/notes", "file:///srv/repos/notes", "", "notes"},
	} {
		repo, path, err := splitTarget(tc.target)
		if err != nil || repo != tc.repo || path != tc.path {
			t.Errorf("%s: got %q %q %v, want %q %q", tc.target, repo, path, err, tc.repo, tc.path)
		}
		if got := (&clone{repo: repo, path: path}).title(); got != tc.title {
			t.Errorf("%s: title %q, want %q", tc.target, got, tc.title)
		}
	}
	for _, bad := range []string{"", "//docs", "https://host/repo//../etc"} {
		if _, _, err := splitTarget(bad); err == nil {
			t.Errorf("%q: accepted", bad)
		}
	}
}
