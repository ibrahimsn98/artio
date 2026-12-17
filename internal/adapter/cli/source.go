package cli

import (
	"github.com/ibrahimsn98/artio/internal/domain"
)

// inferSourceType guesses the marketplace source type of a
// `artio marketplace add <source>` argument given without --type.
//
// It only classifies; it does not rewrite the value. The command then builds
// domain.MarketplaceSource{Type: <result>, Value: <arg>} (with a relative
// local path made absolute first) and calls Validate, which enforces:
//   - SourceGitHub: exactly "owner/repo"
//   - SourceGit:    https://, http://, ssh:// or scp-like git@host:path
//   - SourceURL:    an http(s) URL that serves a marketplace.json (HTTP GET, no clone)
//   - SourceLocal:  a filesystem path (made absolute by the caller)
//
// So a type that does not fit the raw value is rejected later with a clear
// error, never silently "fixed".
//
// The unambiguous cases are pinned by source_test.go. The open decisions are
// yours (see TODO below).
func inferSourceType(arg string) domain.SourceType {
	// TODO(you): implement (5-10 lines). Pinned by TestInferSourceType:
	//   "./x", "../x", "/abs", "~/x"           → SourceLocal
	//   "git@host:o/r.git", "ssh://…"          → SourceGit
	//   "owner/repo"                           → SourceGitHub
	//   "https://example.com/marketplace.json" → SourceURL
	//
	// Your decisions (add a test case for each in source_test.go):
	//   1. "https://github.com/o/r" (or any https URL not ending in .json):
	//      SourceGit (clone it) or SourceURL (fetch it)? Note SourceGitHub
	//      would fail Validate, which wants bare "owner/repo".
	//   2. "foo/bar": GitHub owner/repo, or a relative folder? Stay purely
	//      string-based, or check whether ./foo/bar exists on disk?
	//   3. Anything unrecognised ("plain-word"): which type, knowing Validate
	//      runs next and will reject a mismatch?
	_ = arg // delete this line once implemented
	return ""
}
