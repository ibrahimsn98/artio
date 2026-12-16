package claudecode

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/ibrahimsn98/artio/internal/adapter/tool/shared"
	"github.com/ibrahimsn98/artio/internal/domain"
	"github.com/ibrahimsn98/artio/internal/platform/execx"
)

// gitTimeout bounds `git rev-parse`, like the per-source update timeout.
const gitTimeout = 15 * time.Second

// Check compares the marketplaces, user-scope plugins and shared-installer
// skills with their upstream. Reading Claude Code's files can fail the
// check; an upstream that cannot be reached only makes its items unknown.
func (p updatePort) Check(ctx context.Context) ([]domain.UpdateStatus, error) {
	mkts, err := p.listMarketplaces()
	if err != nil {
		return nil, err
	}
	plugins, err := p.listPlugins()
	if err != nil {
		return nil, err
	}
	skills, err := p.listSkills()
	if err != nil {
		return nil, err
	}
	byName := make(map[string]domain.Marketplace, len(mkts))
	for _, m := range mkts {
		byName[m.Name] = m
	}
	out := shared.CheckClaudeFormat(ctx, p.o, shared.ClaudeFormatInput{
		Tool:         domain.ClaudeCode,
		Marketplaces: mkts,
		Plugins:      plugins,
		// Only the identity is compared, so no manifest is returned.
		LocalManifest: func(name string) (shared.MarketplaceManifest, string, error) {
			id, err := p.localIdentity(ctx, byName[name])
			return shared.MarketplaceManifest{}, id, err
		},
	})
	return append(out, shared.CheckSharedSkills(ctx, p.o, skills, domain.ClaudeCode)...), nil
}

// localIdentity identifies a marketplace's local copy the way
// CheckClaudeFormat identifies its upstream: the sha256 of the catalog file
// for local and url sources (they are not git clones), else the clone's
// HEAD commit.
func (a *Adapter) localIdentity(ctx context.Context, m domain.Marketplace) (string, error) {
	if m.Location == "" {
		return "", fmt.Errorf("marketplace %q has no local copy", m.Name)
	}
	switch m.Source.Type {
	case domain.SourceLocal, domain.SourceURL:
		b, err := os.ReadFile(manifestPath(m.Location)) //nolint:gosec // G304: a marketplace copy Claude Code manages
		if err != nil {
			return "", err
		}
		sum := sha256.Sum256(b)
		return hex.EncodeToString(sum[:]), nil
	}
	return a.gitHead(ctx, m.Location)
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
