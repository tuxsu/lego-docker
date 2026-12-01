package version

import (
	"runtime/debug"
	"testing"
)

func TestResolveBuildMetadata(t *testing.T) {
	settings := []debug.BuildSetting{
		{Key: "GOOS", Value: "linux"},
		{Key: "vcs.revision", Value: "checkout-commit"},
		{Key: "vcs.time", Value: "2026-12-01T03:00:00Z"},
	}
	for _, test := range []struct {
		name          string
		commit        string
		buildDate     string
		settings      []debug.BuildSetting
		wantCommit    string
		wantBuildDate string
	}{
		{"checkout defaults", "unknown", "unknown", settings, "checkout-commit", "2026-12-01T03:00:00Z"},
		{"explicit commit", "release-commit", "unknown", settings, "release-commit", "2026-12-01T03:00:00Z"},
		{"explicit date", "unknown", "release-date", settings, "checkout-commit", "release-date"},
		{"explicit metadata", "release-commit", "release-date", settings, "release-commit", "release-date"},
		{"missing metadata", "unknown", "unknown", nil, "unknown", "unknown"},
	} {
		t.Run(test.name, func(t *testing.T) {
			commit, buildDate := resolveBuildMetadata(test.commit, test.buildDate, test.settings)
			if commit != test.wantCommit || buildDate != test.wantBuildDate {
				t.Fatalf("metadata = (%q, %q), want (%q, %q)", commit, buildDate, test.wantCommit, test.wantBuildDate)
			}
		})
	}
}
