package claudecode

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/ibrahimsn98/artio/internal/adapter/tool/shared"
	"github.com/ibrahimsn98/artio/internal/domain"
)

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
	installs, err := p.installPaths()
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
		InstallPath: func(id string) string { return installs[id] },
	})
	return append(out, shared.CheckSharedSkills(ctx, p.o, skills, domain.ClaudeCode)...), nil
}

// localIdentity identifies a marketplace's local copy the way
// CheckClaudeFormat identifies its upstream: the CatalogDigest of the
// catalog file for local and url sources (they are not git clones; Claude
// Code saves a url catalog without its final newline), else the clone's
// HEAD commit, or the commit prefix of a copy Claude Code downloaded
// instead of cloning (see downloadedCommit).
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
		return shared.CatalogDigest(b), nil
	}
	if id, ok, err := downloadedCommit(m.Location); ok {
		return id, err
	}
	return shared.GitHead(ctx, a.o, m.Location)
}

// gcsSHAFile is where Claude Code records the revision of a marketplace it
// downloaded from its own storage instead of cloning, as it does the
// official one. The format is Claude Code's and undocumented: 40 lowercase
// hex digits, of which the first gcsCommitLen are the upstream commit's.
const gcsSHAFile = ".gcs-sha"

const gcsCommitLen = 12

var gcsSHAFormat = regexp.MustCompile(`^[0-9a-f]{40}$`)

// downloadedCommit returns the upstream commit prefix recorded in a
// marketplace copy Claude Code downloaded rather than cloned. ok is false
// when dir is a git checkout (git knows better) or has no gcsSHAFile. A
// gcsSHAFile in any other shape is an error, not a guess.
func downloadedCommit(dir string) (commit string, ok bool, err error) {
	if _, err := os.Lstat(filepath.Join(dir, ".git")); err == nil {
		return "", false, nil
	}
	p := filepath.Join(dir, gcsSHAFile)
	b, err := os.ReadFile(p) //nolint:gosec // G304: a marketplace copy Claude Code manages
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "", false, nil
	case err != nil:
		return "", true, err
	}
	s := strings.TrimSpace(string(b))
	if !gcsSHAFormat.MatchString(s) {
		return "", true, fmt.Errorf("%s does not hold 40 lowercase hex digits", p)
	}
	return s[:gcsCommitLen], true, nil
}
