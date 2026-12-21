package apidto_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ibrahimsn98/artio/internal/adapter/apidto"
	"github.com/ibrahimsn98/artio/internal/domain"
)

func ptr[T any](v T) *T { return &v }

func TestMapping_MCPRoundTrip(t *testing.T) {
	cases := map[string]domain.MCPServer{
		"stdio": {
			Name: "fs", Transport: domain.TransportStdio, Command: "npx",
			Args: []string{"-y", "server"}, Env: map[string]string{"TOKEN": "s3cret"},
			Enabled: ptr(true), Scope: domain.ScopeUser,
			Extra: map[string]any{"timeout": float64(30), "nested": map[string]any{"a": []any{"b"}}},
		},
		"http": {
			Name: "api", Transport: domain.TransportHTTP, URL: "https://x.test/mcp",
			Headers: map[string]string{"Authorization": "Bearer t"}, Enabled: ptr(false), Scope: domain.ScopeProject,
		},
		"enabled nil": {Name: "n", Transport: domain.TransportSSE, URL: "https://x.test/sse"},
		"masked stays masked": {
			Name: "m", Transport: domain.TransportStdio, Command: "c",
			Env:     map[string]string{"K": domain.SecretMask},
			Headers: map[string]string{"H": domain.SecretMask},
		},
	}
	for name, in := range cases {
		t.Run(name, func(t *testing.T) {
			dto := apidto.MCPServerToDTO(in)
			raw, err := json.Marshal(dto)
			if err != nil {
				t.Fatal(err)
			}
			var back apidto.McpServer
			if err := json.Unmarshal(raw, &back); err != nil {
				t.Fatal(err)
			}
			got, err := apidto.MCPServerFromDTO(back)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, in) {
				t.Fatalf("round trip\n got %#v\nwant %#v", got, in)
			}
		})
	}
	t.Run("enabled omitted on the wire when nil", func(t *testing.T) {
		raw, _ := json.Marshal(apidto.MCPServerToDTO(cases["enabled nil"]))
		var m map[string]any
		_ = json.Unmarshal(raw, &m)
		if _, ok := m["enabled"]; ok {
			t.Fatalf("enabled present: %s", raw)
		}
	})
	t.Run("unknown transport rejected", func(t *testing.T) {
		_, err := apidto.MCPServerFromDTO(apidto.McpServer{Name: "x", Transport: "carrier-pigeon"})
		if !errors.Is(err, domain.ErrInvalidArgument) {
			t.Fatalf("err = %v", err)
		}
	})
}

func TestMapping_CapabilitiesFlattenSorted(t *testing.T) {
	caps := domain.Capabilities{
		domain.KindSkill: {
			domain.ActUpdate: {Supported: true, Via: domain.ViaCLI, Command: "x", File: "/cfg/settings.json"},
		},
		domain.KindMCP: {
			domain.ActRemove: {},
			domain.ActAdd:    {Supported: true, Via: domain.ViaFile},
		},
		domain.KindMarketplace: {domain.ActList: {Supported: true, Via: domain.ViaCLI}},
	}
	got := apidto.CapabilitiesToDTO(caps)
	var keys []string
	for _, c := range got {
		keys = append(keys, string(c.Kind)+"/"+string(c.Action))
	}
	want := []string{"marketplace/list", "mcp/add", "mcp/remove", "skill/update"}
	if !reflect.DeepEqual(keys, want) {
		t.Fatalf("order = %v, want %v", keys, want)
	}
	if got[2].Via != nil || got[2].Supported {
		t.Fatalf("unsupported capability = %+v", got[2])
	}
	if got[3].Via == nil || *got[3].Via != apidto.ViaCli || *got[3].Command != "x" || got[3].File == nil || *got[3].File != "/cfg/settings.json" {
		t.Fatalf("skill/update = %+v", got[3])
	}
	if got[1].File != nil {
		t.Fatalf("mcp/add has no file besides its command, got %q", *got[1].File)
	}
	if empty := apidto.CapabilitiesToDTO(nil); empty == nil || len(empty) != 0 {
		t.Fatalf("nil caps should map to empty non-nil slice, got %#v", empty)
	}
}

func TestMapping_SettingsDurationsAsStrings(t *testing.T) {
	in := domain.DefaultSettings()
	in.Tools = map[domain.ToolID]domain.ToolOverride{domain.Pi: {ConfigDir: "/p", Binary: "pi", Disabled: true}}
	dto := apidto.SettingsToDTO(in, "/cfg/settings.json")
	raw, _ := json.Marshal(dto)
	var m map[string]any
	_ = json.Unmarshal(raw, &m)
	if m["updateStaleAfter"] != "6h" || m["commandTimeout"] != "2m" || m["path"] != "/cfg/settings.json" {
		t.Fatalf("wire = %s", raw)
	}
	got, err := apidto.SettingsFromDTO(dto)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, in) {
		t.Fatalf("round trip\n got %#v\nwant %#v", got, in)
	}
	for _, bad := range []string{"", "6 hours", "x"} {
		d := dto
		d.CommandTimeout = bad
		if _, err := apidto.SettingsFromDTO(d); !errors.Is(err, domain.ErrInvalidArgument) {
			t.Fatalf("%q: err = %v", bad, err)
		}
	}
}

func TestMapping_MarketplaceSourceRoundTrip(t *testing.T) {
	for _, in := range []domain.MarketplaceSource{
		{Type: domain.SourceGitHub, Value: "o/r", Ref: "main"},
		{Type: domain.SourceGit, Value: "https://h/r.git"},
		{Type: domain.SourceURL, Value: "https://h/m.json"},
		{Type: domain.SourceLocal, Value: "/abs"},
	} {
		got, err := apidto.MarketplaceSourceFromDTO(apidto.MarketplaceSourceToDTO(in))
		if err != nil || got != in {
			t.Fatalf("%+v -> %+v, %v", in, got, err)
		}
	}
	for _, typ := range []domain.SourceType{"", "svn"} {
		dto := apidto.MarketplaceSourceToDTO(domain.MarketplaceSource{Type: typ, Value: "v"})
		if dto.Type != apidto.SourceTypeUnknown {
			t.Fatalf("%q mapped to %q", typ, dto.Type)
		}
	}
	_, err := apidto.MarketplaceSourceFromDTO(apidto.MarketplaceSource{Type: apidto.SourceTypeUnknown, Value: "v"})
	if !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("unknown err = %v", err)
	}
}

func TestMapping_ReadOnlyTypes(t *testing.T) {
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	if got := apidto.PluginToDTO(domain.Plugin{ID: "a@b"}); got.InstalledAt != nil || got.UpdatedAt != nil || got.Enabled != nil {
		t.Fatalf("zero values should be omitted: %+v", got)
	}
	p := apidto.PluginToDTO(domain.Plugin{ID: "a@b", InstalledAt: now, Enabled: ptr(true), Remote: true})
	if p.InstalledAt == nil || !p.InstalledAt.Equal(now) || *p.Enabled != true || !p.Remote {
		t.Fatalf("plugin = %+v", p)
	}
	rep := apidto.UpdateReportToDTO(domain.UpdateReport{CheckedAt: now, Items: []domain.UpdateStatus{
		{Tool: domain.Pi, Kind: domain.KindPlugin, Ref: "r", State: domain.StateAvailable, Error: "e"},
	}}, true)
	if !rep.Stale || len(rep.Items) != 1 || *rep.Items[0].Error != "e" || rep.Items[0].CheckedAt != nil {
		t.Fatalf("report = %+v", rep)
	}
	if empty := apidto.UpdateReportToDTO(domain.UpdateReport{}, true); empty.Items == nil || empty.CheckedAt != nil {
		t.Fatalf("empty report = %+v", empty)
	}
	op := apidto.OpResultToDTO(domain.OpResult{})
	if op.Commands == nil {
		t.Fatal("commands must be non-nil")
	}
	sd := apidto.SkillDetailToDTO(domain.SkillDetail{Skill: domain.Skill{Name: "s", Source: &domain.SkillSource{Repo: "r"}}, Body: "b"})
	if sd.Source == nil || sd.Source.Repo != "r" || sd.Frontmatter == nil || sd.Body != "b" {
		t.Fatalf("skill detail = %+v", sd)
	}
	mp := apidto.MarketplaceToDTO(domain.Marketplace{Name: "m", LastUpdated: now})
	if mp.LastUpdated == nil || mp.Source.Type != apidto.SourceTypeUnknown {
		t.Fatalf("marketplace = %+v", mp)
	}
	_ = apidto.ToolToDTO(domain.Tool{ID: domain.Pi}, "")
	_ = apidto.CatalogEntryToDTO(domain.CatalogEntry{Name: "c"})
}

func TestMapping_SkillUsage(t *testing.T) {
	used := domain.Skill{Name: "s", Usage: &domain.Usage{
		Count: 12, LastUsed: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC),
	}}
	const want = `"usage":{"count":12,"lastUsedAt":"2026-01-02T03:04:05Z"}`
	for name, dto := range map[string]any{
		"skill":  apidto.SkillToDTO(used),
		"detail": apidto.SkillDetailToDTO(domain.SkillDetail{Skill: used}),
	} {
		if b, err := json.Marshal(dto); err != nil || !strings.Contains(string(b), want) {
			t.Errorf("%s = %s, %v; want it to contain %s", name, b, err, want)
		}
	}
	// Left out, not zero: a tool without a record must not look unused.
	if b, err := json.Marshal(apidto.SkillToDTO(domain.Skill{Name: "s"})); err != nil || strings.Contains(string(b), "usage") {
		t.Errorf("skill without a record = %s, %v; want no usage", b, err)
	}
}

func TestMapping_OpResultNotes(t *testing.T) {
	op := apidto.OpResultToDTO(domain.OpResult{Notes: []string{"first", "second"}})
	if op.Notes == nil || !slices.Equal(*op.Notes, []string{"first", "second"}) {
		t.Fatalf("notes = %v, want [first second]", op.Notes)
	}
	if b, err := json.Marshal(apidto.OpResultToDTO(domain.OpResult{})); err != nil || strings.Contains(string(b), "notes") {
		t.Errorf("result without notes = %s, %v; want no notes", b, err)
	}
}

// A compile-time check that the generated strict interface exposes the plugin
// catalog as its own operation returning a CatalogEntry slice.
var _ = func(s apidto.StrictServerInterface) (apidto.ListPluginCatalogResponseObject, error) {
	return s.ListPluginCatalog(context.Background(), apidto.ListPluginCatalogRequestObject{})
}

var _ apidto.ListPluginCatalog200JSONResponse = []apidto.CatalogEntry{}

func TestDisplayDir(t *testing.T) {
	cases := []struct {
		name, dir, home, want string
	}{
		{"inside home", "/Users/alice/.claude", "/Users/alice", "~/.claude"},
		{"nested inside home", "/Users/alice/.config/opencode", "/Users/alice", "~/.config/opencode"},
		{"equal to home", "/Users/alice", "/Users/alice", "~"},
		{"home with trailing slash", "/Users/alice/.codex", "/Users/alice/", "~/.codex"},
		{"segment-aware prefix", "/Users/alice/.claude", "/Users/al", "/Users/alice/.claude"},
		{"outside home", "/opt/tools/pi", "/Users/alice", "/opt/tools/pi"},
		{"empty home", "/Users/alice/.claude", "", "/Users/alice/.claude"},
		{"root home", "/Users/alice/.claude", "/", "/Users/alice/.claude"},
		{"empty dir", "", "/Users/alice", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := apidto.DisplayDir(c.dir, c.home); got != c.want {
				t.Fatalf("DisplayDir(%q, %q) = %q, want %q", c.dir, c.home, got, c.want)
			}
		})
	}
}

func TestToolToDTO_DisplayDir(t *testing.T) {
	got := apidto.ToolToDTO(domain.Tool{ID: domain.Pi, ConfigDir: "/home/u/.pi/agent"}, "/home/u")
	if got.ConfigDir != "/home/u/.pi/agent" || got.DisplayDir != "~/.pi/agent" {
		t.Fatalf("configDir = %q, displayDir = %q", got.ConfigDir, got.DisplayDir)
	}
}
