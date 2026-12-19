package cli

import (
	"strings"

	"github.com/ibrahimsn98/artio/internal/domain"
)

// inferSourceType guesses the source type of `artio marketplace add
// <source>` from how <source> is written, or returns "" when nothing fits:
//   - a path starting with "/", "./", "../" or "~/" (or just ".", ".." or
//     "~") is local. A bare "a/b" never is, even if that folder exists, so
//     the answer does not depend on the working directory;
//   - an http(s) URL ending in ".json" is the URL of a marketplace.json;
//   - any other URL git can clone is a git repository, also a github.com
//     link;
//   - "owner/repo" is a GitHub repository.
func inferSourceType(arg string) domain.SourceType {
	fits := func(t domain.SourceType) bool {
		return domain.MarketplaceSource{Type: t, Value: arg}.Validate() == nil
	}
	first, _, _ := strings.Cut(arg, "/")
	switch {
	case arg != "" && (first == "" || first == "." || first == ".." || first == "~"):
		return domain.SourceLocal
	case fits(domain.SourceURL) && strings.HasSuffix(arg, ".json"):
		return domain.SourceURL
	case fits(domain.SourceGit):
		return domain.SourceGit
	case fits(domain.SourceGitHub):
		return domain.SourceGitHub
	}
	return ""
}
