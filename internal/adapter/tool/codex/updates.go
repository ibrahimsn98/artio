package codex

import (
	"context"

	"golang.org/x/sync/errgroup"

	"github.com/ibrahimsn98/artio/internal/adapter/tool/shared"
	"github.com/ibrahimsn98/artio/internal/domain"
)

// updateParallelism bounds concurrent upstream lookups within one check.
const updateParallelism = 4

// Why Codex items are StateUnknown even when every lookup succeeds.
const (
	noRevisionReason = "Codex records no installed revision for marketplaces"
	noUpstreamReason = "Codex records no upstream version for plugins"
)

// Check reports the update state of what Codex lists. Codex records no
// installed revision for a git marketplace and no upstream version for a
// plugin, so neither can be compared:
//   - a git marketplace is StateUnknown with Latest, its upstream head at
//     its ref (Remote.LsRemote), and noRevisionReason;
//   - a plugin is StateUnknown with Current, its cached version, and
//     noUpstreamReason;
//   - shared-installer skills are compared by commit (CheckSharedSkills).
//
// Local marketplaces cannot be upgraded and are not listed. Reading Codex's
// files can fail the check; an upstream that cannot be reached only makes
// its item unknown, with the error.
func (p updatePort) Check(ctx context.Context) ([]domain.UpdateStatus, error) {
	mkts, err := p.listMarketplaces()
	if err != nil {
		return nil, err
	}
	plugins, err := p.installedPlugins()
	if err != nil {
		return nil, err
	}
	skills, err := p.listSkills()
	if err != nil {
		return nil, err
	}
	out := p.checkMarketplaces(ctx, mkts)
	for _, pl := range plugins {
		out = append(out, domain.UpdateStatus{
			Tool: domain.Codex, Kind: domain.KindPlugin, Ref: pl.ID, Current: pl.Version, State: domain.StateUnknown,
			Error: noUpstreamReason,
		})
	}
	return append(out, shared.CheckSharedSkills(ctx, p.o, skills, domain.Codex)...), nil
}

// checkMarketplaces looks up the upstream head of each git marketplace, at
// most updateParallelism at a time.
func (a *Adapter) checkMarketplaces(ctx context.Context, mkts []domain.Marketplace) []domain.UpdateStatus {
	var (
		out  []domain.UpdateStatus
		srcs []domain.MarketplaceSource
	)
	for _, m := range mkts {
		if isGit(m.Source) {
			out = append(out, domain.UpdateStatus{Tool: domain.Codex, Kind: domain.KindMarketplace, Ref: m.Name, State: domain.StateUnknown})
			srcs = append(srcs, m.Source)
		}
	}
	if a.o.Remote == nil {
		for i := range out {
			out[i].Error = "no remote client configured for update checks"
		}
		return out
	}
	var g errgroup.Group
	g.SetLimit(updateParallelism)
	for i, src := range srcs {
		g.Go(func() error {
			sha, err := a.o.Remote.LsRemote(ctx, gitURL(src), src.Ref)
			if err != nil {
				out[i].Error = err.Error()
			} else {
				out[i].Latest, out[i].Error = sha, noRevisionReason
			}
			return nil
		})
	}
	_ = g.Wait()
	return out
}

// gitURL returns the clone URL of a github or git source.
func gitURL(src domain.MarketplaceSource) string {
	if src.Type == domain.SourceGitHub {
		return "https://github.com/" + src.Value + ".git"
	}
	return src.Value
}
