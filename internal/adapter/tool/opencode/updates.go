package opencode

import (
	"context"
	"strings"

	"golang.org/x/mod/semver"

	"github.com/ibrahimsn98/artio/internal/domain"
)

// Check is implemented in a later commit.
func (updatePort) Check(context.Context) ([]domain.UpdateStatus, error) { return nil, nil }

// versionState decides whether latest, npm's latest version of a plugin,
// is an update over current, its exact pin. It follows the rules of the
// shared Claude-format checker:
//   - a placeholder ("", "unknown", "0.0.0") or a non-semver value on either
//     side cannot be compared: StateUnknown;
//   - pre-releases are opt-in by what is pinned: a stable pin is never
//     offered a pre-release, a pre-release pin moves to a newer pre-release
//     or the final release;
//   - otherwise StateAvailable iff latest is strictly greater (a pin ahead
//     of npm's latest is not an update).
func versionState(current, latest string) domain.UpdateState {
	cur, lat := canonicalSemver(current), canonicalSemver(latest)
	switch {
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

// canonicalSemver returns v in the "v"-prefixed form golang.org/x/mod/semver
// expects, or "" when v is a placeholder or not valid semver.
func canonicalSemver(v string) string {
	v = strings.TrimSpace(v)
	switch strings.TrimPrefix(v, "v") {
	case "", "unknown", "0.0.0":
		return ""
	}
	if !strings.HasPrefix(v, "v") {
		v = "v" + v
	}
	if !semver.IsValid(v) {
		return ""
	}
	return v
}
