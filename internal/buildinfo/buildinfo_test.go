package buildinfo

import (
	"runtime/debug"
	"testing"
)

func TestDescribe(t *testing.T) {
	module := func(v string) *debug.BuildInfo { return &debug.BuildInfo{Main: debug.Module{Version: v}} }
	tests := []struct {
		name                  string
		version, commit, date string
		info                  *debug.BuildInfo
		want                  string
	}{
		{"release or make build", "v1.2.0", "abc1234", "2026-01-02T03:04:05Z", module("v9.9.9"), "artio v1.2.0 (abc1234, 2026-01-02T03:04:05Z)"},
		{"go install", "", "", "", module("v1.2.0"), "artio v1.2.0"},
		{"go build without version control", "", "", "", module("(devel)"), "artio dev"},
		{"no module version", "", "", "", module(""), "artio dev"},
		{"no build info", "", "", "", nil, "artio dev"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := describe(tt.version, tt.commit, tt.date, tt.info); got != tt.want {
				t.Fatalf("describe() = %q, want %q", got, tt.want)
			}
		})
	}
}
