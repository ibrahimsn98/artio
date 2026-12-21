package domain

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestMCPServer_Masked(t *testing.T) {
	s := MCPServer{Name: "n", Env: map[string]string{"K": "v"}, Headers: map[string]string{"H": "h"}, Args: []string{"a"}}
	m := s.Masked()
	if m.Env["K"] != SecretMask || m.Headers["H"] != SecretMask {
		t.Fatalf("not masked: %+v", m)
	}
	if s.Env["K"] != "v" || s.Headers["H"] != "h" {
		t.Fatal("original mutated")
	}
	m.Args[0] = "z"
	if s.Args[0] != "a" {
		t.Fatal("args not deep-copied")
	}
}

func TestMCPServer_MergeSecrets(t *testing.T) {
	prev := MCPServer{Env: map[string]string{"K": "secret"}, Headers: map[string]string{"H": "hs"}}
	next := MCPServer{
		Name: "n", Transport: TransportStdio, Command: "c",
		Env:     map[string]string{"K": SecretMask, "N": "x"},
		Headers: map[string]string{"H": SecretMask},
	}
	got := next.MergeSecrets(prev)
	if !reflect.DeepEqual(got.Env, map[string]string{"K": "secret", "N": "x"}) {
		t.Fatalf("env: %v", got.Env)
	}
	if got.Headers["H"] != "hs" {
		t.Fatalf("headers: %v", got.Headers)
	}
	if next.Env["K"] != SecretMask {
		t.Fatal("receiver mutated")
	}
	// masked key absent from prev stays masked and fails Validate
	orphan := MCPServer{Name: "n", Transport: TransportStdio, Command: "c", Env: map[string]string{"Z": SecretMask}}
	merged := orphan.MergeSecrets(prev)
	if merged.Env["Z"] != SecretMask {
		t.Fatal("mask should be kept")
	}
	if err := merged.Validate(); !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("want ErrInvalidArgument, got %v", err)
	}
}

func TestMCPServer_Validate(t *testing.T) {
	tests := []struct {
		name string
		s    MCPServer
		ok   bool
	}{
		{"stdio ok", MCPServer{Name: "a", Transport: TransportStdio, Command: "x"}, true},
		{"http ok", MCPServer{Name: "a", Transport: TransportHTTP, URL: "https://x"}, true},
		{"stdio no command", MCPServer{Name: "a", Transport: TransportStdio}, false},
		{"http no url", MCPServer{Name: "a", Transport: TransportHTTP}, false},
		{"sse no url", MCPServer{Name: "a", Transport: TransportSSE}, false},
		{"ws no url", MCPServer{Name: "a", Transport: TransportWS}, false},
		{"no name", MCPServer{Transport: TransportStdio, Command: "x"}, false},
		{"unknown transport", MCPServer{Name: "a", Transport: "foo"}, false},
		{"masked header", MCPServer{Name: "a", Transport: TransportHTTP, URL: "https://x", Headers: map[string]string{"A": SecretMask}}, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.s.Validate()
			if tc.ok && err != nil {
				t.Fatal(err)
			}
			if !tc.ok && !errors.Is(err, ErrInvalidArgument) {
				t.Fatalf("want ErrInvalidArgument, got %v", err)
			}
		})
	}
}

func TestValidateSkillName(t *testing.T) {
	for _, n := range []string{"../etc", "a/b", `a\b`, ".hidden", "", "a..b"} {
		if err := ValidateSkillName(n); !errors.Is(err, ErrInvalidArgument) {
			t.Errorf("%q: want ErrInvalidArgument, got %v", n, err)
		}
	}
	if err := ValidateSkillName("my-skill"); err != nil {
		t.Error(err)
	}
}

// TestMarketplaceSource_ValidateRef pins that only a repository has a
// branch, tag or commit: a marketplace.json address or a folder has none.
func TestMarketplaceSource_ValidateRef(t *testing.T) {
	tests := []struct {
		name string
		s    MarketplaceSource
		ok   bool
	}{
		{"github at a ref", MarketplaceSource{Type: SourceGitHub, Value: "owner/repo", Ref: "v1"}, true},
		{"git at a ref", MarketplaceSource{Type: SourceGit, Value: "https://git.example.com/t/p.git", Ref: "main"}, true},
		{"url at a ref", MarketplaceSource{Type: SourceURL, Value: "https://example.com/marketplace.json", Ref: "v1"}, false},
		{"local at a ref", MarketplaceSource{Type: SourceLocal, Value: "/srv/plugins", Ref: "v1"}, false},
		{"url without a ref", MarketplaceSource{Type: SourceURL, Value: "https://example.com/marketplace.json"}, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.s.Validate()
			if tc.ok {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if !errors.Is(err, ErrInvalidArgument) || !strings.Contains(err.Error(), "ref") {
				t.Fatalf("err = %v, want ErrInvalidArgument naming the ref", err)
			}
		})
	}
}

func TestMarketplaceSource_Validate(t *testing.T) {
	tests := []struct {
		name string
		s    MarketplaceSource
		ok   bool
	}{
		{"github ok", MarketplaceSource{Type: SourceGitHub, Value: "owner/repo"}, true},
		{"github dots", MarketplaceSource{Type: SourceGitHub, Value: "my-org/my_repo.git"}, true},
		{"github one segment", MarketplaceSource{Type: SourceGitHub, Value: "owner"}, false},
		{"github three", MarketplaceSource{Type: SourceGitHub, Value: "a/b/c"}, false},
		{"github empty seg", MarketplaceSource{Type: SourceGitHub, Value: "a/"}, false},
		{"github bad char", MarketplaceSource{Type: SourceGitHub, Value: "a b/c"}, false},
		{"git https", MarketplaceSource{Type: SourceGit, Value: "https://h/r.git"}, true},
		{"git ssh", MarketplaceSource{Type: SourceGit, Value: "ssh://git@h/r.git"}, true},
		{"git scp", MarketplaceSource{Type: SourceGit, Value: "git@github.com:o/r.git"}, true},
		{"git http", MarketplaceSource{Type: SourceGit, Value: "http://h/r"}, true},
		{"git ftp", MarketplaceSource{Type: SourceGit, Value: "ftp://h/r"}, false},
		{"url https", MarketplaceSource{Type: SourceURL, Value: "https://h/m.json"}, true},
		{"url ssh", MarketplaceSource{Type: SourceURL, Value: "ssh://h/m"}, false},
		{"local abs", MarketplaceSource{Type: SourceLocal, Value: "/tmp/m"}, true},
		{"local rel", MarketplaceSource{Type: SourceLocal, Value: "rel/path"}, false},
		{"unknown", MarketplaceSource{Type: "zip", Value: "x"}, false},
		{"empty", MarketplaceSource{Type: SourceGitHub}, false},
		{"github dotdot", MarketplaceSource{Type: SourceGitHub, Value: "../.."}, false},
		{"github dot owner", MarketplaceSource{Type: SourceGitHub, Value: "./repo"}, false},
		{"github dotdot repo", MarketplaceSource{Type: SourceGitHub, Value: "owner/.."}, false},
		{"github dash owner", MarketplaceSource{Type: SourceGitHub, Value: "-x/y"}, false},
		{"github dash repo", MarketplaceSource{Type: SourceGitHub, Value: "x/-y"}, false},
		{"git dash", MarketplaceSource{Type: SourceGit, Value: "--upload-pack=x"}, false},
		{"url dash", MarketplaceSource{Type: SourceURL, Value: "-http://x"}, false},
		{"local dash", MarketplaceSource{Type: SourceLocal, Value: "-/abs"}, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.s.Validate()
			if tc.ok && err != nil {
				t.Fatal(err)
			}
			if !tc.ok && !errors.Is(err, ErrInvalidArgument) {
				t.Fatalf("want ErrInvalidArgument, got %v", err)
			}
		})
	}
}

// secretExtraServer is a server whose Extra holds secrets under declared
// keys (nested objects, arrays, a bare string) next to a non-secret key.
func secretExtraServer() MCPServer {
	return MCPServer{
		Name: "n", Transport: TransportHTTP, URL: "https://x",
		Extra: map[string]any{
			"oauth": map[string]any{
				"clientId": "id-1", "clientSecret": "cs-2", "port": float64(8080), "pkce": true,
				"scopes": []any{"scope-3", map[string]any{"deep": "deep-4"}},
			},
			"env":     "TOKEN=env-5",
			"timeout": float64(30),
			"cwd":     "/srv",
		},
		SecretExtra: []string{"env", "oauth"},
	}
}

func TestMCPServer_MaskedCoversSecretExtra(t *testing.T) {
	s := secretExtraServer()
	m := s.Masked()
	want := map[string]any{
		"oauth": map[string]any{
			"clientId": SecretMask, "clientSecret": SecretMask, "port": float64(8080), "pkce": true,
			"scopes": []any{SecretMask, map[string]any{"deep": SecretMask}},
		},
		"env":     SecretMask,
		"timeout": float64(30),
		"cwd":     "/srv",
	}
	if !reflect.DeepEqual(m.Extra, want) {
		t.Fatalf("masked extra = %#v\nwant %#v", m.Extra, want)
	}
	if !reflect.DeepEqual(s, secretExtraServer()) {
		t.Fatalf("original mutated: %#v", s.Extra)
	}
	if !reflect.DeepEqual(m.SecretExtra, s.SecretExtra) {
		t.Fatalf("SecretExtra = %v", m.SecretExtra)
	}
	m.SecretExtra[0] = "z"
	if s.SecretExtra[0] != "env" {
		t.Fatal("SecretExtra not deep-copied")
	}
}

func TestMCPServer_SecretExtraRoundTrip(t *testing.T) {
	prev := secretExtraServer()
	// What a client sends back: the masked server with one non-secret
	// change. The declared keys hold masks only.
	next := prev.Masked()
	next.SecretExtra = nil // a DTO carries no declaration
	next.Extra["timeout"] = float64(60)
	got := next.MergeSecrets(prev)
	want := secretExtraServer().Extra
	want["timeout"] = float64(60)
	if !reflect.DeepEqual(got.Extra, want) {
		t.Fatalf("merged extra = %#v\nwant %#v", got.Extra, want)
	}
	if err := got.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if o := next.Extra["oauth"].(map[string]any); o["clientSecret"] != SecretMask {
		t.Fatal("receiver mutated")
	}

	// A mask whose path has no stored counterpart stays and is rejected.
	for name, extra := range map[string]map[string]any{
		"new member":       {"oauth": map[string]any{"other": SecretMask}, "env": SecretMask},
		"shape changed":    {"oauth": SecretMask, "env": SecretMask},
		"array grew":       {"oauth": map[string]any{"scopes": []any{SecretMask, SecretMask, SecretMask}}, "env": SecretMask},
		"undeclared key":   {"cwd": SecretMask},
		"nested elsewhere": {"timeout": map[string]any{"x": []any{SecretMask}}},
	} {
		in := prev.Masked()
		in.Extra = extra
		merged := in.MergeSecrets(prev)
		if err := merged.Validate(); !errors.Is(err, ErrInvalidArgument) {
			t.Errorf("%s: Validate = %v, want ErrInvalidArgument (extra %#v)", name, err, merged.Extra)
		}
	}
}

func TestMCPServer_ValidateRejectsMaskInExtra(t *testing.T) {
	for name, extra := range map[string]map[string]any{
		"top level": {"token": SecretMask},
		"nested":    {"auth": map[string]any{"k": []any{"ok", SecretMask}}},
	} {
		s := MCPServer{Name: "a", Transport: TransportStdio, Command: "x", Extra: extra}
		if err := s.Validate(); !errors.Is(err, ErrInvalidArgument) {
			t.Errorf("%s: want ErrInvalidArgument, got %v", name, err)
		}
	}
	ok := MCPServer{Name: "a", Transport: TransportStdio, Command: "x", Extra: map[string]any{"cwd": "/x", "n": float64(1), "l": []any{"a"}}}
	if err := ok.Validate(); err != nil {
		t.Fatal(err)
	}
}
