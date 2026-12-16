package domain

import (
	"errors"
	"reflect"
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
