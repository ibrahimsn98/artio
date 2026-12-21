package domain

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"
)

// SourceType is the kind of location a marketplace is fetched from.
type SourceType string

// Known marketplace source types.
const (
	SourceGitHub SourceType = "github"
	SourceGit    SourceType = "git"
	SourceURL    SourceType = "url"
	SourceLocal  SourceType = "local"
)

// MarketplaceSource says where a marketplace comes from.
type MarketplaceSource struct {
	Type  SourceType
	Value string
	Ref   string
}

// Validate checks Value against the rules for Type.
func (s MarketplaceSource) Validate() error {
	bad := func(msg string) error {
		return fmt.Errorf("%w: marketplace source %s %q: %s", ErrInvalidArgument, s.Type, s.Value, msg)
	}
	if strings.HasPrefix(s.Value, "-") {
		return bad("must not start with '-'")
	}
	switch s.Type {
	case SourceGitHub:
		owner, repo, ok := strings.Cut(s.Value, "/")
		if !ok || !githubSegment(owner) || !githubSegment(repo) {
			return bad("want owner/repo")
		}
	case SourceGit:
		if !hasAnyPrefix(s.Value, "https://", "http://", "ssh://") && !scpLike(s.Value) {
			return bad("want https://, http://, ssh:// or git@host:path")
		}
	case SourceURL:
		if !hasAnyPrefix(s.Value, "https://", "http://") {
			return bad("want http(s) URL")
		}
	case SourceLocal:
		if !filepath.IsAbs(s.Value) {
			return bad("want absolute path")
		}
	default:
		return fmt.Errorf("%w: unknown marketplace source type %q", ErrInvalidArgument, s.Type)
	}
	// A marketplace.json address or a folder has no branch, tag or commit.
	if s.Ref != "" && s.Type != SourceGitHub && s.Type != SourceGit {
		return bad(fmt.Sprintf("ref %q: a branch, tag or commit is only for github and git sources", s.Ref))
	}
	return nil
}

// SameSource reports whether a and b name the same marketplace source. Changing
// a marketplace's source uses it twice: to refuse a "change" to the source it
// already has, and afterwards to confirm that the tool now lists the new one.
// It is symmetric.
//
// The type and the ref must match exactly. A GitHub owner/repo ignores letter
// case, as GitHub does. A git address ignores a trailing "/" and ".git". A
// folder is compared after filepath.Clean. A GitHub repository and its git
// address stay different sources: the tool records them differently, and
// someone may switch between the two on purpose.
func SameSource(a, b MarketplaceSource) bool {
	if a.Type != b.Type || a.Ref != b.Ref {
		return false
	}
	switch a.Type {
	case SourceGitHub:
		return strings.EqualFold(a.Value, b.Value)
	case SourceGit:
		return gitRepo(a.Value) == gitRepo(b.Value)
	case SourceLocal:
		return filepath.Clean(a.Value) == filepath.Clean(b.Value)
	default:
		return a.Value == b.Value
	}
}

// gitRepo is a git address without a trailing "/" or ".git".
func gitRepo(addr string) string {
	return strings.TrimSuffix(strings.TrimRight(addr, "/"), ".git")
}

func githubSegment(s string) bool {
	if s == "" || s == "." || s == ".." || strings.HasPrefix(s, "-") {
		return false
	}
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_', r == '.', r == '-':
		default:
			return false
		}
	}
	return true
}

func hasAnyPrefix(s string, prefixes ...string) bool {
	for _, p := range prefixes {
		if len(s) > len(p) && strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}

// scpLike matches git@host:path.
func scpLike(s string) bool {
	rest, ok := strings.CutPrefix(s, "git@")
	if !ok {
		return false
	}
	host, path, ok := strings.Cut(rest, ":")
	return ok && host != "" && path != "" && !strings.Contains(host, "/")
}

// Marketplace is a registered plugin catalog.
type Marketplace struct {
	Name        string
	Source      MarketplaceSource
	Location    string
	LastUpdated time.Time
	AutoUpdate  bool
	Scope       Scope
}
