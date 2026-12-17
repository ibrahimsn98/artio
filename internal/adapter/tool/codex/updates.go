package codex

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"golang.org/x/sync/errgroup"

	"github.com/ibrahimsn98/artio/internal/adapter/tool/shared"
	"github.com/ibrahimsn98/artio/internal/domain"
)

// updateParallelism bounds concurrent upstream lookups within one check.
const updateParallelism = 4

// Why Codex items are StateUnknown even when every lookup succeeds.
const (
	noRevisionReason = "Codex records no installed revision for marketplaces"
	noUpstreamReason = "Codex records no upstream version for plugins from a Git marketplace"
)

// Check reports the update state of what Codex lists:
//   - a git marketplace is StateUnknown with Latest, its upstream head at
//     its ref (Remote.LsRemote), and noRevisionReason: Codex records no
//     installed revision for it;
//   - a plugin from a local marketplace compares its cached version with the
//     version it declares there (shared.LocalPluginStatus);
//   - a plugin from a git marketplace is StateUnknown with Current, its
//     cached version, and noUpstreamReason;
//   - shared-installer skills are compared by commit (CheckSharedSkills).
//
// Local marketplaces cannot be upgraded and are not listed, nor are plugins
// from the user's ChatGPT account, which artio cannot update. Reading Codex's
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
	byName := make(map[string]domain.Marketplace, len(mkts))
	for _, m := range mkts {
		byName[m.Name] = m
	}
	catalogs := map[string]localCatalogResult{}
	for _, pl := range plugins {
		if !pl.Remote {
			out = append(out, pluginStatus(pl.Plugin, byName, catalogs))
		}
	}
	return append(out, shared.CheckSharedSkills(ctx, p.o, skills, domain.Codex)...), nil
}

// localCatalogResult is a local marketplace's catalog, or why it could not
// be read.
type localCatalogResult struct {
	manifest shared.MarketplaceManifest
	err      error
}

// pluginStatus compares a plugin with what its marketplace offers. Only a
// local marketplace can tell: its catalog is read once into catalogs, by
// marketplace name.
func pluginStatus(pl domain.Plugin, mkts map[string]domain.Marketplace, catalogs map[string]localCatalogResult) domain.UpdateStatus {
	st := domain.UpdateStatus{Tool: domain.Codex, Kind: domain.KindPlugin, Ref: pl.ID, Current: pl.Version, State: domain.StateUnknown}
	m, ok := mkts[pl.Marketplace]
	switch {
	case !ok:
		st.Error = fmt.Sprintf("marketplace %q is not configured", pl.Marketplace)
	case isGit(m.Source):
		st.Error = noUpstreamReason
	case m.Source.Type != domain.SourceLocal:
		st.Error = fmt.Sprintf("marketplace %q has a source artio cannot read", m.Name)
	default:
		c, ok := catalogs[m.Name]
		if !ok {
			c.manifest, c.err = readLocalCatalog(m.Source.Value)
			catalogs[m.Name] = c
		}
		if c.err != nil {
			st.Error = c.err.Error()
			return st
		}
		return shared.LocalPluginStatus(domain.Codex, pl, m.Source.Value, c.manifest, pluginManifestPath)
	}
	return st
}

// readLocalCatalog reads the catalog of the local marketplace at root. An
// error names the catalog by its path in the marketplace, with the cause
// alone.
func readLocalCatalog(root string) (shared.MarketplaceManifest, error) {
	b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(localCatalogPath))) //nolint:gosec // G304: the marketplace's configured directory
	if pe := (*fs.PathError)(nil); errors.As(err, &pe) {
		err = pe.Err
	}
	if err == nil {
		m, perr := shared.ParseMarketplaceManifest(b)
		if perr == nil {
			return m, nil
		}
		err = perr
	}
	return shared.MarketplaceManifest{}, fmt.Errorf("read %s in the marketplace: %w", localCatalogPath, err)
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
