package shared

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ibrahimsn98/artio/internal/domain"
)

func TestMarketplaceName(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".claude-plugin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, manifestRel), []byte(`{"name":"local-m","plugins":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	rem := &fakeRemote{
		files: map[string]fakeFile{
			m1URL + "##" + manifestRel:                    {data: []byte(m1Manifest), sha: shaB},
			"https://example.com/m.git#v2#" + manifestRel: {data: []byte(`{"name":"at-ref"}`), sha: shaC},
		},
		http: map[string][]byte{"https://example.com/catalog.json": []byte(`{"name":"from-url"}`)},
	}
	o := Options{Remote: rem}
	tests := []struct {
		name string
		src  domain.MarketplaceSource
		want string
	}{
		{"github", domain.MarketplaceSource{Type: domain.SourceGitHub, Value: "owner/m1"}, "m1"},
		{"git at a ref", domain.MarketplaceSource{Type: domain.SourceGit, Value: "https://example.com/m.git", Ref: "v2"}, "at-ref"},
		{"url", domain.MarketplaceSource{Type: domain.SourceURL, Value: "https://example.com/catalog.json"}, "from-url"},
		{"local folder", domain.MarketplaceSource{Type: domain.SourceLocal, Value: dir}, "local-m"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := MarketplaceName(context.Background(), o, tc.src)
			if err != nil || got != tc.want {
				t.Fatalf("MarketplaceName = %q, %v; want %q", got, err, tc.want)
			}
		})
	}
}

func TestMarketplaceName_Errors(t *testing.T) {
	broken := errors.New("repository not found")
	rem := &fakeRemote{
		files: map[string]fakeFile{
			"https://github.com/owner/unnamed.git##" + manifestRel: {data: []byte(`{"plugins":[]}`), sha: shaB},
			"https://github.com/owner/notjson.git##" + manifestRel: {data: []byte(`<html>`), sha: shaB},
		},
		errs: map[string]error{"fetch https://github.com/owner/gone.git##" + manifestRel: broken},
	}
	gh := func(v string) domain.MarketplaceSource {
		return domain.MarketplaceSource{Type: domain.SourceGitHub, Value: v}
	}
	tests := []struct {
		name    string
		o       Options
		src     domain.MarketplaceSource
		wantErr string
	}{
		{"repository fails", Options{Remote: rem}, gh("owner/gone"), "repository not found"},
		{"no name in the catalog", Options{Remote: rem}, gh("owner/unnamed"), "declares no name"},
		{"not a catalog", Options{Remote: rem}, gh("owner/notjson"), "parse marketplace manifest"},
		{"no remote reader", Options{}, gh("owner/m1"), "remote"},
		{"missing folder", Options{}, domain.MarketplaceSource{Type: domain.SourceLocal, Value: filepath.Join(t.TempDir(), "none")}, "no such file"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := MarketplaceName(context.Background(), tc.o, tc.src)
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("MarketplaceName = %q, %v; want an error with %q", got, err, tc.wantErr)
			}
		})
	}
}
