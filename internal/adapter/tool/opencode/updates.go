package opencode

import (
	"context"
	"strings"

	"golang.org/x/mod/semver"
	"golang.org/x/sync/errgroup"

	"github.com/ibrahimsn98/artio/internal/adapter/tool/shared"
	"github.com/ibrahimsn98/artio/internal/domain"
)

// updateParallelism bounds concurrent npm lookups within one check.
const updateParallelism = 4

// Check reports the update state of the config file's npm plugins and the
// shared-installer skills:
//   - a plugin pinned to an exact version compares npm's latest version
//     with the pin (versionState);
//   - an unpinned plugin, or one pinned to a range or tag, is StateUnknown
//     and not looked up: OpenCode updates it when it starts;
//   - local plugins (paths, V1 tuples, plugin files) are not checked;
//   - shared skills are compared by commit (CheckSharedSkills).
//
// Reading OpenCode's files can fail the check; a registry that cannot be
// reached only makes its plugin unknown, with the error.
func (p updatePort) Check(ctx context.Context) ([]domain.UpdateStatus, error) {
	plugins, err := p.configPlugins()
	if err != nil {
		return nil, err
	}
	skills, err := p.listSkills()
	if err != nil {
		return nil, err
	}
	out := p.checkPlugins(ctx, plugins)
	return append(out, shared.CheckSharedSkills(ctx, p.o, skills, domain.OpenCode)...), nil
}

// checkPlugins checks each npm plugin once, in config order, looking up at
// most updateParallelism packages at a time.
func (a *Adapter) checkPlugins(ctx context.Context, plugins []domain.Plugin) []domain.UpdateStatus {
	var out []domain.UpdateStatus
	var pending []int // indexes into out awaiting npm's latest version
	seen := map[string]bool{}
	for _, pl := range plugins {
		if pl.ReadOnly || seen[pl.ID] {
			continue
		}
		seen[pl.ID] = true
		st := domain.UpdateStatus{Tool: domain.OpenCode, Kind: domain.KindPlugin, Ref: pl.ID, Current: pl.Version, State: domain.StateUnknown}
		if exactPin(pl.Version) {
			if a.o.Remote == nil {
				st.Error = "no remote client configured for update checks"
			} else {
				pending = append(pending, len(out))
			}
		}
		out = append(out, st)
	}
	var g errgroup.Group
	g.SetLimit(updateParallelism)
	for _, i := range pending {
		name, _ := splitSpec(out[i].Ref)
		g.Go(func() error {
			latest, err := a.o.Remote.NPMLatest(ctx, name)
			if err != nil {
				out[i].Error = err.Error()
				return nil
			}
			out[i].Latest = latest
			out[i].State = versionState(out[i].Current, latest)
			return nil
		})
	}
	_ = g.Wait()
	return out
}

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
