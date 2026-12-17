package shared

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/ibrahimsn98/artio/internal/domain"
)

// decode parses JSON the way adapters read config files.
func decode(t *testing.T, s string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

// viaJSON round-trips v through encoding/json, as a write and re-read would.
func viaJSON(t *testing.T, v map[string]any) map[string]any {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return decode(t, string(b))
}

func TestMCPFromClaudeJSON(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want domain.MCPServer
	}{
		{
			name: "stdio without type",
			raw:  `{"command":"npx","args":["-y","pkg"],"env":{"TOKEN":"t"}}`,
			want: domain.MCPServer{
				Name: "s", Transport: domain.TransportStdio, Command: "npx", Args: []string{"-y", "pkg"},
				Env: map[string]string{"TOKEN": "t"}, Scope: domain.ScopeUser,
			},
		},
		{
			name: "http",
			raw:  `{"type":"http","url":"https://mcp.example.com/mcp","headers":{"Authorization":"Bearer x"}}`,
			want: domain.MCPServer{
				Name: "s", Transport: domain.TransportHTTP, URL: "https://mcp.example.com/mcp",
				Headers: map[string]string{"Authorization": "Bearer x"}, Scope: domain.ScopeUser,
			},
		},
		{
			name: "sse",
			raw:  `{"type":"sse","url":"https://mcp.example.com/sse"}`,
			want: domain.MCPServer{Name: "s", Transport: domain.TransportSSE, URL: "https://mcp.example.com/sse", Scope: domain.ScopeUser},
		},
		{
			name: "url without type",
			raw:  `{"url":"https://mcp.example.com/mcp"}`,
			want: domain.MCPServer{Name: "s", Transport: domain.TransportHTTP, URL: "https://mcp.example.com/mcp", Scope: domain.ScopeUser},
		},
		{
			name: "unknown keys and mistyped known keys go to Extra",
			raw:  `{"type":"stdio","command":"x","alwaysLoad":true,"timeout":30,"args":"not-a-list"}`,
			want: domain.MCPServer{
				Name: "s", Transport: domain.TransportStdio, Command: "x", Scope: domain.ScopeUser,
				Extra: map[string]any{"alwaysLoad": true, "timeout": float64(30), "args": "not-a-list"},
			},
		},
		{
			name: "non-string env and header values are stringified, never parked in Extra",
			raw: `{"command":"x",
				"env":{"API_KEY":"sk-env","PORT":8080,"RATIO":0.5,"DEBUG":true,"UNSET":null,
					"NESTED":{"token":"sk-nested"},"LIST":["sk-list",1]},
				"headers":{"Authorization":"Bearer sk-header","X-Retry":3}}`,
			want: domain.MCPServer{
				Name: "s", Transport: domain.TransportStdio, Command: "x", Scope: domain.ScopeUser,
				Env: map[string]string{
					"API_KEY": "sk-env", "PORT": "8080", "RATIO": "0.5", "DEBUG": "true", "UNSET": "",
					"NESTED": `{"token":"sk-nested"}`, "LIST": `["sk-list",1]`,
				},
				Headers: map[string]string{"Authorization": "Bearer sk-header", "X-Retry": "3"},
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := MCPFromClaudeJSON("s", decode(t, tc.raw))
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got  %#v\nwant %#v", got, tc.want)
			}
		})
	}
}

// TestMCPFromClaudeJSON_NonStringEnvStaysMaskable pins Review Focus #6: a
// non-string value in env or headers never leaves another value of the same
// map (or itself) outside what domain masking covers.
func TestMCPFromClaudeJSON_NonStringEnvStaysMaskable(t *testing.T) {
	raw := decode(t, `{"command":"x",
		"env":{"API_KEY":"sk-env","PORT":8080,"DEBUG":false,"NESTED":{"token":"sk-nested"},"LIST":["sk-list"]},
		"headers":{"Authorization":"Bearer sk-header","X-Retry":3,"X-Obj":{"k":"sk-hobj"}}}`)
	s := MCPFromClaudeJSON("s", raw)
	if _, ok := s.Extra["env"]; ok {
		t.Fatalf("env parked in Extra: %#v", s.Extra)
	}
	if _, ok := s.Extra["headers"]; ok {
		t.Fatalf("headers parked in Extra: %#v", s.Extra)
	}
	masked, err := json.Marshal(s.Masked())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(masked), "sk-") {
		t.Fatalf("secret survives masking: %s", masked)
	}
	// Written back, the scalars are strings: the tools read env as strings.
	out := viaJSON(t, MCPToClaudeJSON(s))
	env, _ := out["env"].(map[string]any)
	if env["PORT"] != "8080" || env["DEBUG"] != "false" || env["API_KEY"] != "sk-env" {
		t.Fatalf("env written back as %#v", env)
	}
}

func TestMCPFromClaudeJSON_InMemoryNumbers(t *testing.T) {
	// Callers may decode with UseNumber or build maps in memory.
	raw := map[string]any{"command": "x", "env": map[string]any{"N": json.Number("42"), "I": 7, "F": 1e21}}
	got := MCPFromClaudeJSON("s", raw).Env
	want := map[string]string{"N": "42", "I": "7", "F": "1000000000000000000000"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Env = %#v, want %#v", got, want)
	}
}

func TestMCPClaudeJSON_RoundTrip(t *testing.T) {
	raws := []string{
		`{"type":"stdio","command":"npx","args":["-y","pkg"],"env":{"TOKEN":"t"},"alwaysLoad":true}`,
		`{"type":"http","url":"https://mcp.example.com/mcp","headers":{"Authorization":"Bearer x"}}`,
		`{"type":"ws","url":"wss://mcp.example.com/ws","oauth":{"clientId":"c"}}`,
		`{"type":"stdio","command":"x","args":"not-a-list"}`,
	}
	for _, raw := range raws {
		in := decode(t, raw)
		s := MCPFromClaudeJSON("s", in)
		out := viaJSON(t, MCPToClaudeJSON(s))
		if !reflect.DeepEqual(out, in) {
			t.Errorf("round trip of %s\ngot  %#v\nwant %#v", raw, out, in)
		}
		// Re-reading the written JSON gives the same server.
		if again := MCPFromClaudeJSON("s", out); !reflect.DeepEqual(again, s) {
			t.Errorf("re-read of %s\ngot  %#v\nwant %#v", raw, again, s)
		}
	}

	t.Run("alwaysLoad survives an edit", func(t *testing.T) {
		s := MCPFromClaudeJSON("s", decode(t, raws[0]))
		if s.Extra["alwaysLoad"] != true {
			t.Fatalf("Extra = %#v", s.Extra)
		}
		s.Args = []string{"-y", "pkg@2"}
		out := MCPToClaudeJSON(s)
		if out["alwaysLoad"] != true {
			t.Fatalf("alwaysLoad lost: %#v", out)
		}
	})

	t.Run("http maps to TransportHTTP", func(t *testing.T) {
		s := MCPFromClaudeJSON("s", decode(t, raws[1]))
		if s.Transport != domain.TransportHTTP || s.Headers["Authorization"] != "Bearer x" {
			t.Fatalf("got %#v", s)
		}
	})
}

func TestMCPToClaudeJSON_OmitsEmpty(t *testing.T) {
	enabled := true
	s := domain.MCPServer{
		Name: "s", Transport: domain.TransportStdio, Command: "x",
		Args: []string{}, Env: map[string]string{}, Enabled: &enabled, Scope: domain.ScopeUser,
	}
	got := MCPToClaudeJSON(s)
	want := map[string]any{"type": "stdio", "command": "x"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v, want %#v", got, want)
	}
	// Extra never overrides the typed fields, and is not aliased.
	s.Extra = map[string]any{"command": "stale", "keep": 1}
	got = MCPToClaudeJSON(s)
	if got["command"] != "x" || got["keep"] != 1 {
		t.Fatalf("got %#v", got)
	}
	got["keep"] = 2
	if s.Extra["keep"] != 1 {
		t.Fatal("result aliases Extra")
	}
}
