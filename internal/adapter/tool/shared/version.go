package shared

import (
	"strings"

	"golang.org/x/mod/semver"

	"github.com/ibrahimsn98/artio/internal/domain"
)

// compareVersions decides whether latest (the version a marketplace manifest
// advertises upstream) is an update over current (the version installed
// locally). It is used by the Claude-format update checker for both Claude
// Code and OMP plugins.
//
// The fixed rules, pinned by version_test.go:
//   - A placeholder on either side ("", "unknown", "0.0.0", surrounding
//     whitespace ignored) means the version cannot be compared: StateUnknown.
//     The caller then falls back to comparing commit SHAs.
//   - Both semver (with or without a leading "v"): StateAvailable iff latest is
//     strictly greater; otherwise StateUpToDate (a local build ahead of the
//     manifest is not an update).
//   - Both non-semver: StateAvailable iff the strings differ.
//
// Two policy calls (pinned by the extra cases in version_test.go):
//   - Pre-releases are opt-in by what is installed: a stable install is never
//     offered a pre-release (1.0.0 -> 1.1.0-rc.1 is up to date), while a
//     pre-release install moves to a newer pre-release or the final release.
//   - Mixed inputs (one side semver, the other not, e.g. "1.2.0" vs "a1b2c3d")
//     cannot be ordered, so they are StateUnknown and the caller falls back to
//     the commit SHA comparison instead of guessing.
func compareVersions(current, latest string) domain.UpdateState {
	current, latest = strings.TrimSpace(current), strings.TrimSpace(latest)
	if isPlaceholderVersion(current) || isPlaceholderVersion(latest) {
		return domain.StateUnknown
	}
	cur, lat := canonicalSemver(current), canonicalSemver(latest)
	switch {
	case cur == "" && lat == "":
		if current == latest {
			return domain.StateUpToDate
		}
		return domain.StateAvailable
	case cur == "" || lat == "":
		return domain.StateUnknown
	case semver.Prerelease(cur) == "" && semver.Prerelease(lat) != "":
		return domain.StateUpToDate
	case semver.Compare(lat, cur) > 0:
		return domain.StateAvailable
	default:
		return domain.StateUpToDate
	}
}

// isPlaceholderVersion reports whether v (already trimmed) carries no usable
// version: tools write "", "unknown" or "0.0.0" when a manifest has none.
func isPlaceholderVersion(v string) bool {
	switch strings.TrimPrefix(v, "v") {
	case "", "unknown", "0.0.0":
		return true
	}
	return false
}

// canonicalSemver returns v in the "v"-prefixed form golang.org/x/mod/semver
// expects, or "" when v is not valid semver.
func canonicalSemver(v string) string {
	if !strings.HasPrefix(v, "v") {
		v = "v" + v
	}
	if !semver.IsValid(v) {
		return ""
	}
	return v
}
