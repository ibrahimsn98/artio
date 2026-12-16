package omp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ibrahimsn98/artio/internal/adapter/tool/shared"
	"github.com/ibrahimsn98/artio/internal/domain"
	"github.com/ibrahimsn98/artio/internal/platform/execx"
)

// gitTimeout bounds `git rev-parse`, like the per-source update timeout.
const gitTimeout = 15 * time.Second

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
	})
	return append(out, shared.CheckSharedSkills(ctx, p.o, skills, domain.OMP)...), nil
}

// localIdentity identifies a marketplace's local copy the way
// CheckClaudeFormat identifies its upstream. OMP clones github and git
// marketplaces into the catalog's directory: the identity is the clone's
// HEAD commit, and without a .git directory there is none (the root
// marketplace.json is re-serialized by OMP, so hashing it would never match
// upstream). Local and url sources are identified by the sha256 of the
// catalog file.
func (a *Adapter) localIdentity(ctx context.Context, m domain.Marketplace, catalogPath string) (string, error) {
	if catalogPath == "" {
		return "", fmt.Errorf("marketplace %q has no local copy", m.Name)
	}
	if m.Source.Type == domain.SourceGitHub || m.Source.Type == domain.SourceGit {
		dir := filepath.Dir(catalogPath)
		if _, err := os.Stat(filepath.Join(dir, ".git")); err != nil {
			return "", fmt.Errorf("marketplace %q: no git checkout to compare", m.Name)
		}
		return a.gitHead(ctx, dir)
	}
	b, err := os.ReadFile(catalogPath) //nolint:gosec // G304: a marketplace copy OMP manages
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), nil
}

// gitHead runs `git -C <dir> rev-parse HEAD` through the Runner.
func (a *Adapter) gitHead(ctx context.Context, dir string) (string, error) {
	run := a.o.Runner
	if run == nil {
		run = execx.OSRunner{}
	}
	res, err := run.Run(ctx, execx.Cmd{Path: "git", Args: []string{"-C", dir, "rev-parse", "HEAD"}, Timeout: gitTimeout})
	if err != nil {
		return "", fmt.Errorf("git rev-parse HEAD in %s: %w", dir, err)
	}
	sha := strings.TrimSpace(res.Stdout)
	if sha == "" {
		return "", fmt.Errorf("git rev-parse HEAD in %s: no output", dir)
	}
	return sha, nil
}
