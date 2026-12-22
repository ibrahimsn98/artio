package shared

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/ibrahimsn98/artio/internal/domain"
)

// MarketplaceName returns the name that the Claude-format catalog at src
// declares, read the way the update check reads it: github and git sources at
// their ref, url sources over HTTP, local ones from disk. Moving a marketplace
// to src is safe only when this is its current name: a tool adds a catalog of
// another name as a second marketplace.
func MarketplaceName(ctx context.Context, o Options, src domain.MarketplaceSource) (string, error) {
	r := fetchClaudeManifest(ctx, o, src)
	if r.err != nil {
		return "", r.err
	}
	if r.manifest.Name == "" {
		return "", errors.New("the catalog declares no name")
	}
	return r.manifest.Name, nil
}

// FindMarketplace returns the marketplace called name that list returns, or
// an error wrapping domain.ErrNotFound.
func FindMarketplace(list func() ([]domain.Marketplace, error), name string) (domain.Marketplace, error) {
	all, err := list()
	if err != nil {
		return domain.Marketplace{}, err
	}
	i := slices.IndexFunc(all, func(m domain.Marketplace) bool { return m.Name == name })
	if i < 0 {
		return domain.Marketplace{}, fmt.Errorf("%w: marketplace %q", domain.ErrNotFound, name)
	}
	return all[i], nil
}

// CheckMarketplaceName refuses, with domain.ErrInvalidArgument, to move the
// marketplace name to src unless the catalog at src can be read and is named
// name too. Adapters call it before they change anything.
func CheckMarketplaceName(ctx context.Context, o Options, name string, src domain.MarketplaceSource) error {
	got, err := MarketplaceName(ctx, o, src)
	if err != nil {
		return fmt.Errorf("%w: cannot read the marketplace from %s: %w", domain.ErrInvalidArgument, sourceAt(src), err)
	}
	if got != name {
		return fmt.Errorf("%w: %s holds the marketplace %q, not %q", domain.ErrInvalidArgument, sourceAt(src), got, name)
	}
	return nil
}

// sourceAt names src the way the move prompts do: its source argument, then
// "at <ref>" when it has a branch, tag or commit, which is where the catalog
// was read.
func sourceAt(src domain.MarketplaceSource) string {
	if src.Ref == "" {
		return SourceArg(src)
	}
	return SourceArg(src) + " at " + src.Ref
}
