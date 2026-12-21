package shared

import (
	"context"
	"fmt"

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
		return "", fmt.Errorf("the marketplace catalog at %s declares no name", SourceArg(src))
	}
	return r.manifest.Name, nil
}
