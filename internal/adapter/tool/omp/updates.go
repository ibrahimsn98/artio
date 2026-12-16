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
// marketplaces: a clone (a .git directory in its root) is identified by its
// HEAD commit. Anything else, including local and url sources, is identified
// by the sha256 of the catalog file.
func (a *Adapter) localIdentity(ctx context.Context, m domain.Marketplace, catalogPath string) (string, error) {
	if catalogPath == "" {
		return "", fmt.Errorf("marketplace %q has no local copy", m.Name)
	}
	if m.Source.Type == domain.SourceGitHub || m.Source.Type == domain.SourceGit {
		if root := cloneRoot(catalogPath); root != "" {
			return a.gitHead(ctx, root)
		}
	}
	b, err := os.ReadFile(catalogPath) //nolint:gosec // G304: a marketplace copy OMP manages
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), nil
}

// cloneRoot returns the git clone holding catalogPath: its directory, or that
// directory's parent when the catalog sits in .omp-plugin or .claude-plugin.
// It is "" when neither holds a .git entry.
func cloneRoot(catalogPath string) string {
	dir := filepath.Dir(catalogPath)
	if base := filepath.Base(dir); base == ".omp-plugin" || base == ".claude-plugin" {
		if hasGit(filepath.Dir(dir)) {
			return filepath.Dir(dir)
		}
	}
	if hasGit(dir) {
		return dir
	}
	return ""
}

func hasGit(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, ".git"))
	return err == nil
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
