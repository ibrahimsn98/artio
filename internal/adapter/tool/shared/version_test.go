package shared

import (
	"testing"

	"github.com/ibrahimsn98/artio/internal/domain"
)

func TestCompareVersions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name            string
		current, latest string
		want            domain.UpdateState
	}{
		{"semver newer", "1.2.0", "1.3.0", domain.StateAvailable},
		{"semver patch newer", "1.2.9", "1.2.10", domain.StateAvailable},
		{"semver equal", "1.3.0", "1.3.0", domain.StateUpToDate},
		{"v prefix equal", "v1.3.0", "1.3.0", domain.StateUpToDate},
		{"v prefix newer", "1.3.0", "v2.0.0", domain.StateAvailable},
		{"local ahead", "2.0.0", "1.9.9", domain.StateUpToDate},
		{"prerelease to release", "1.0.0-beta.1", "1.0.0", domain.StateAvailable},
		{"whitespace trimmed", " 1.2.0 ", "1.2.0\n", domain.StateUpToDate},
		{"non-semver differ", "2024.01.05", "2024.02.01", domain.StateAvailable},
		{"non-semver equal", "abc", "abc", domain.StateUpToDate},
		{"current empty", "", "1.0.0", domain.StateUnknown},
		{"current unknown", "unknown", "1.0.0", domain.StateUnknown},
		{"current zero", "0.0.0", "1.0.0", domain.StateUnknown},
		{"latest empty", "1.0.0", "", domain.StateUnknown},
		{"latest zero", "1.0.0", "0.0.0", domain.StateUnknown},
		{"latest v-prefixed zero", "1.0.0", "v0.0.0", domain.StateUnknown},
		{"stable not offered prerelease", "1.0.0", "1.1.0-rc.1", domain.StateUpToDate},
		{"prerelease to newer prerelease", "1.1.0-rc.1", "1.1.0-rc.2", domain.StateAvailable},
		{"prerelease ahead of release", "1.1.0-rc.1", "1.0.0", domain.StateUpToDate},
		{"mixed semver and sha", "1.2.0", "a1b2c3d", domain.StateUnknown},
		{"mixed sha and semver", "a1b2c3d", "1.2.0", domain.StateUnknown},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := compareVersions(tc.current, tc.latest); got != tc.want {
				t.Errorf("compareVersions(%q, %q) = %q, want %q", tc.current, tc.latest, got, tc.want)
			}
		})
	}
}
