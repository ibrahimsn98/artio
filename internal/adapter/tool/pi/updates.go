package pi

import (
	"context"
	"path/filepath"
	"strings"

	"golang.org/x/sync/errgroup"

	"github.com/ibrahimsn98/artio/internal/adapter/tool/shared"
	"github.com/ibrahimsn98/artio/internal/domain"
)

// updateParallelism bounds concurrent npm lookups within one check.
const updateParallelism = 4

// Check reports the update state of settings.json's packages and the
// shared-installer skills:
//   - an npm package pinned to an exact version compares npm's latest
//     version with the pin (shared.SemverState);
//   - an unpinned npm package, one pinned to a range or tag, and a git
//     source are StateUnknown, with the reason, and not looked up;
//   - local paths are not checked;
//   - shared skills are compared by commit (CheckSharedSkills).
//
// Reading Pi's files can fail the check; a registry that cannot be reached
// only makes its package unknown, with the error.
func (p updatePort) Check(ctx context.Context) ([]domain.UpdateStatus, error) {
	plugins, err := p.listPlugins()
	if err != nil {
		return nil, err
	}
	skills, err := p.listSkills()
	if err != nil {
		return nil, err
	}
	out := p.checkPlugins(ctx, plugins)
	return append(out, shared.CheckSharedSkills(ctx, p.o, skills, domain.Pi)...), nil
}

// isLocal reports whether a package source is a path on disk.
func isLocal(source string) bool {
	return strings.HasPrefix(source, ".") || strings.HasPrefix(source, "~") || filepath.IsAbs(source)
}

// checkPlugins checks each package once, in config order, looking up at
// most updateParallelism npm packages at a time.
func (a *Adapter) checkPlugins(ctx context.Context, plugins []domain.Plugin) []domain.UpdateStatus {
	var out []domain.UpdateStatus
	var pending []int // indexes into out awaiting npm's latest version
	seen := map[string]bool{}
	for _, pl := range plugins {
		if isLocal(pl.Source) || seen[pl.ID] {
			continue
		}
		seen[pl.ID] = true
		st := domain.UpdateStatus{Tool: domain.Pi, Kind: domain.KindPlugin, Ref: pl.ID, Current: pl.Version, State: domain.StateUnknown}
		switch {
		case !strings.HasPrefix(pl.Source, "npm:"):
			st.Error = "not an npm package; no version to compare"
		case !shared.ExactPin(pl.Version):
			st.Error = shared.UnpinnedReason(pl.Version, "nothing to compare")
		case a.o.Remote == nil:
			st.Error = "no remote client configured for update checks"
		default:
			pending = append(pending, len(out))
		}
		out = append(out, st)
	}
	var g errgroup.Group
	g.SetLimit(updateParallelism)
	for _, i := range pending {
		name, _ := splitSource(out[i].Ref)
		g.Go(func() error {
			latest, err := a.o.Remote.NPMLatest(ctx, name)
			if err != nil {
				out[i].Error = err.Error()
				return nil
			}
			out[i].Latest = latest
			out[i].State = shared.SemverState(out[i].Current, latest)
			if out[i].State == domain.StateUnknown {
				out[i].Error = shared.NPMLatestReason(out[i].Current, latest)
			}
			return nil
		})
	}
	_ = g.Wait()
	return out
}
