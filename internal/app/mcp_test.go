package app_test

import (
	"errors"
	"testing"

	"github.com/ibrahimsn98/artio/internal/domain"
)

func srv(name string) domain.MCPServer {
	return domain.MCPServer{
		Name: name, Transport: domain.TransportStdio, Command: "run",
		Env:     map[string]string{"K": "secret"},
		Headers: map[string]string{"Authorization": "tok"},
	}
}

func seedMCP(e *env, servers ...domain.MCPServer) {
	e.adapter.MCPPort.Servers = append(e.adapter.MCPPort.Servers, servers...)
}

func TestMCPService_ListMasksByDefault(t *testing.T) {
	e := newEnv(t)
	seedMCP(e, srv("a"))
	got, err := e.app.MCP.List(ctx, domain.ClaudeCode, false)
	if err != nil || len(got) != 1 {
		t.Fatalf("got %v %v", got, err)
	}
	if got[0].Env["K"] != domain.SecretMask || got[0].Headers["Authorization"] != domain.SecretMask {
		t.Fatalf("not masked: %+v", got[0])
	}
	one, err := e.app.MCP.Get(ctx, domain.ClaudeCode, "a", false)
	if err != nil || one.Env["K"] != domain.SecretMask {
		t.Fatalf("get not masked: %+v %v", one, err)
	}
}

func TestMCPService_RevealShowsValues(t *testing.T) {
	e := newEnv(t)
	seedMCP(e, srv("a"))
	got, err := e.app.MCP.List(ctx, domain.ClaudeCode, true)
	if err != nil || got[0].Env["K"] != "secret" {
		t.Fatalf("got %+v %v", got, err)
	}
	one, err := e.app.MCP.Get(ctx, domain.ClaudeCode, "a", true)
	if err != nil || one.Headers["Authorization"] != "tok" {
		t.Fatalf("get: %+v %v", one, err)
	}
}

func TestMCPService_UpdateMergesMaskedSecrets(t *testing.T) {
	e := newEnv(t)
	seedMCP(e, srv("a"))
	in := srv("a")
	in.Env = map[string]string{"K": domain.SecretMask, "NEW": "v"}
	in.Headers = map[string]string{"Authorization": domain.SecretMask}
	res, err := e.app.MCP.Update(ctx, domain.ClaudeCode, in)
	if err != nil || !res.RestartHint {
		t.Fatalf("update: %+v %v", res, err)
	}
	got := e.adapter.MCPPort.Servers[0]
	if got.Env["K"] != "secret" || got.Env["NEW"] != "v" || got.Headers["Authorization"] != "tok" {
		t.Fatalf("port received %+v", got)
	}
}

func TestMCPService_UpdateUnknownMaskedKeyRejected(t *testing.T) {
	e := newEnv(t)
	seedMCP(e, srv("a"))
	in := srv("a")
	in.Env = map[string]string{"OTHER": domain.SecretMask}
	if _, err := e.app.MCP.Update(ctx, domain.ClaudeCode, in); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("err = %v", err)
	}
}

func TestMCPService_UpdateMissingNotFound(t *testing.T) {
	e := newEnv(t)
	if _, err := e.app.MCP.Update(ctx, domain.ClaudeCode, srv("nope")); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("err = %v", err)
	}
}

func TestMCPService_AddDuplicateConflict(t *testing.T) {
	e := newEnv(t)
	seedMCP(e, srv("a"))
	if _, err := e.app.MCP.Add(ctx, domain.ClaudeCode, srv("a")); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("err = %v", err)
	}
	res, err := e.app.MCP.Add(ctx, domain.ClaudeCode, srv("b"))
	if err != nil || !res.RestartHint {
		t.Fatalf("add: %+v %v", res, err)
	}
}

func TestMCPService_AddValidates(t *testing.T) {
	e := newEnv(t)
	bad := srv("a")
	bad.Env["K"] = domain.SecretMask
	if _, err := e.app.MCP.Add(ctx, domain.ClaudeCode, bad); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("err = %v", err)
	}
	if got := e.adapter.MCPPort.CallLog(); len(got) != 0 {
		t.Fatalf("port called: %v", got)
	}
}

func TestMCPService_RemoveAndSetEnabled(t *testing.T) {
	e := newEnv(t)
	seedMCP(e, srv("a"))
	res, err := e.app.MCP.SetEnabled(ctx, domain.ClaudeCode, "a", false)
	if err != nil || !res.RestartHint {
		t.Fatalf("setEnabled: %+v %v", res, err)
	}
	if res, err = e.app.MCP.Remove(ctx, domain.ClaudeCode, "a"); err != nil || !res.RestartHint {
		t.Fatalf("remove: %+v %v", res, err)
	}
	if _, err = e.app.MCP.Remove(ctx, domain.ClaudeCode, "a"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("remove again: %v", err)
	}
}

func TestMCPService_CapabilityMapping(t *testing.T) {
	cases := []struct {
		name string
		drop domain.Action
		call func(e *env) error
	}{
		{"add", domain.ActAdd, func(e *env) error { _, err := e.app.MCP.Add(ctx, domain.ClaudeCode, srv("n")); return err }},
		{"update", domain.ActEdit, func(e *env) error { _, err := e.app.MCP.Update(ctx, domain.ClaudeCode, srv("a")); return err }},
		{"remove", domain.ActRemove, func(e *env) error { _, err := e.app.MCP.Remove(ctx, domain.ClaudeCode, "a"); return err }},
		{"enable", domain.ActEnable, func(e *env) error { _, err := e.app.MCP.SetEnabled(ctx, domain.ClaudeCode, "a", true); return err }},
		{"disable", domain.ActDisable, func(e *env) error { _, err := e.app.MCP.SetEnabled(ctx, domain.ClaudeCode, "a", false); return err }},
		{"get", domain.ActView, func(e *env) error { _, err := e.app.MCP.Get(ctx, domain.ClaudeCode, "a", true); return err }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			seedMCP(e, srv("a"))
			delete(e.adapter.Tool.Capabilities[domain.KindMCP], c.drop)
			if err := c.call(e); !errors.Is(err, domain.ErrNotSupported) {
				t.Fatalf("err = %v", err)
			}
			if got := e.adapter.MCPPort.CallLog(); len(got) != 0 {
				t.Fatalf("port called: %v", got)
			}
		})
	}
}

func TestMCPService_NoPortNotSupported(t *testing.T) {
	e := newEnv(t)
	e.adapter.MCPPort = nil
	if _, err := e.app.MCP.List(ctx, domain.ClaudeCode, false); !errors.Is(err, domain.ErrNotSupported) {
		t.Fatalf("err = %v", err)
	}
}

func TestMutation_SetsRestartHint(t *testing.T) {
	e := newEnv(t)
	seedPlugins(e, "p@m")
	seedSkills(e, skill("s", false))
	seedMCP(e, srv("m"))
	e.adapter.MarketplacesPort.Marketplaces = []domain.Marketplace{{Name: "mk"}}
	calls := []struct {
		name string
		f    func() (domain.OpResult, error)
	}{
		{"mp.update", func() (domain.OpResult, error) { return e.app.Marketplaces.Update(ctx, domain.ClaudeCode, "mk") }},
		{"plugin.upd", func() (domain.OpResult, error) { return e.app.Plugins.Update(ctx, domain.ClaudeCode, "p@m") }},
		{"skill.upd", func() (domain.OpResult, error) { return e.app.Skills.Update(ctx, domain.ClaudeCode, "s") }},
		{"mcp.enable", func() (domain.OpResult, error) { return e.app.MCP.SetEnabled(ctx, domain.ClaudeCode, "m", true) }},
		{"mcp.remove", func() (domain.OpResult, error) { return e.app.MCP.Remove(ctx, domain.ClaudeCode, "m") }},
		{"skill.del", func() (domain.OpResult, error) { return e.app.Skills.Delete(ctx, domain.ClaudeCode, "s") }},
		{"plugin.unin", func() (domain.OpResult, error) { return e.app.Plugins.Uninstall(ctx, domain.ClaudeCode, "p@m") }},
	}
	for _, c := range calls {
		res, err := c.f()
		if err != nil || !res.RestartHint {
			t.Errorf("%s: %+v %v", c.name, res, err)
		}
	}
}

// A server read masked and sent back keeps the secrets in its declared
// Extra keys, as `artio mcp edit` and a PUT from the UI do.
func TestMCPService_UpdateRestoresMaskedExtra(t *testing.T) {
	e := newEnv(t)
	s := srv("a")
	s.Extra = map[string]any{"oauth": map[string]any{"clientSecret": "cs-1"}, "cwd": "/srv"}
	s.SecretExtra = []string{"oauth"}
	seedMCP(e, s)
	in, err := e.app.MCP.Get(ctx, domain.ClaudeCode, "a", false)
	if err != nil {
		t.Fatal(err)
	}
	if in.Extra["oauth"].(map[string]any)["clientSecret"] != domain.SecretMask {
		t.Fatalf("not masked: %+v", in.Extra)
	}
	in.Extra["cwd"] = "/new"
	if _, err := e.app.MCP.Update(ctx, domain.ClaudeCode, in); err != nil {
		t.Fatal(err)
	}
	got := e.adapter.MCPPort.Servers[0]
	if got.Extra["oauth"].(map[string]any)["clientSecret"] != "cs-1" || got.Extra["cwd"] != "/new" {
		t.Fatalf("port received %+v", got.Extra)
	}
	in.Extra["oauth"] = map[string]any{"other": domain.SecretMask}
	if _, err := e.app.MCP.Update(ctx, domain.ClaudeCode, in); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("leftover mask: err = %v", err)
	}
}
