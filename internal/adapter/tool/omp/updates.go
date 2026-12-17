package omp

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/ibrahimsn98/artio/internal/adapter/tool/shared"
	"github.com/ibrahimsn98/artio/internal/domain"
)

// Check compares the marketplaces, marketplace plugins and shared-installer
// skills with their upstream. npm plugins have no marketplace and are not
// checked. Reading OMP's files can fail the check; an upstream that cannot
// be reached only makes its items unknown.
func (p updatePort) Check(ctx context.Context) ([]domain.UpdateStatus, error) {
	mkts, err := p.listMarketplaces()
	if err != nil {
		return nil, err
	}
	all, err := p.listPlugins()
	if err != nil {
		return nil, err
	}
	skills, err := p.listSkills()
	if err != nil {
		return nil, err
	}
	catalogs, err := p.catalogPaths()
	if err != nil {
		return nil, err
	}
	installs, err := p.installPaths()
	if err != nil {
		return nil, err
	}
	var plugins []domain.Plugin
	for _, pl := range all {
		if pl.Marketplace != "" {
			plugins = append(plugins, pl)
		}
	}
	byName := make(map[string]domain.Marketplace, len(mkts))
	for _, m := range mkts {
		byName[m.Name] = m
	}
	out := shared.CheckClaudeFormat(ctx, p.o, shared.ClaudeFormatInput{
		Tool:         domain.OMP,
		Marketplaces: mkts,
		Plugins:      plugins,
		// Only the identity is compared, so no manifest is returned.
		LocalManifest: func(name string) (shared.MarketplaceManifest, string, error) {
			id, err := p.localIdentity(ctx, byName[name], catalogs[name])
			return shared.MarketplaceManifest{}, id, err
		},
		InstallPath: func(id string) string { return installs[id] },
	})
	return append(out, shared.CheckSharedSkills(ctx, p.o, skills, domain.OMP)...), nil
}

// localIdentity identifies a marketplace's local copy the way
// CheckClaudeFormat identifies its upstream. OMP clones github and git
// marketplaces into the catalog's directory: the identity is the clone's
// HEAD commit, and without a .git directory there is none (the root
// marketplace.json is re-serialized by OMP, so hashing it would never match
// upstream). Local and url sources are identified by the CatalogDigest of
// the catalog file.
func (a *Adapter) localIdentity(ctx context.Context, m domain.Marketplace, catalogPath string) (string, error) {
	if catalogPath == "" {
		return "", fmt.Errorf("marketplace %q has no local copy", m.Name)
	}
	if m.Source.Type == domain.SourceGitHub || m.Source.Type == domain.SourceGit {
		dir := filepath.Dir(catalogPath)
		if _, err := os.Stat(filepath.Join(dir, ".git")); err != nil {
			return "", fmt.Errorf("marketplace %q: no git checkout to compare", m.Name)
		}
		return shared.GitHead(ctx, a.o, dir)
	}
	b, err := os.ReadFile(catalogPath) //nolint:gosec // G304: a marketplace copy OMP manages
	if err != nil {
		return "", err
	}
	return shared.CatalogDigest(b), nil
}
