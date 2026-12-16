package app_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/ibrahimsn98/artio/internal/domain"
)

func TestPluginService_UnsupportedCapabilityNotCalled(t *testing.T) {
	e := newEnv(t)
	delete(e.adapter.Tool.Capabilities[domain.KindPlugin], domain.ActAdd)
	_, err := e.app.Plugins.Install(ctx, domain.ClaudeCode, "p@m")
	if !errors.Is(err, domain.ErrNotSupported) {
		t.Fatalf("err = %v", err)
	}
	if got := e.adapter.PluginsPort.CallLog(); len(got) != 0 {
		t.Fatalf("port called: %v", got)
	}
}

func TestPluginService_CapabilityMapping(t *testing.T) {
	cases := []struct {
		name string
		drop domain.Action
		call func(e *env) error
	}{
		{"uninstall", domain.ActRemove, func(e *env) error { _, err := e.app.Plugins.Uninstall(ctx, domain.ClaudeCode, "p"); return err }},
		{"enable", domain.ActEnable, func(e *env) error { _, err := e.app.Plugins.SetEnabled(ctx, domain.ClaudeCode, "p", true); return err }},
		{"disable", domain.ActDisable, func(e *env) error { _, err := e.app.Plugins.SetEnabled(ctx, domain.ClaudeCode, "p", false); return err }},
		{"update", domain.ActUpdate, func(e *env) error { _, err := e.app.Plugins.Update(ctx, domain.ClaudeCode, "p"); return err }},
		{"catalog", domain.ActList, func(e *env) error { _, err := e.app.Plugins.Catalog(ctx, domain.ClaudeCode); return err }},
		{"updateAll", domain.ActUpdate, func(e *env) error { _, err := e.app.Plugins.UpdateAll(ctx, domain.ClaudeCode); return err }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			delete(e.adapter.Tool.Capabilities[domain.KindPlugin], c.drop)
			if err := c.call(e); !errors.Is(err, domain.ErrNotSupported) {
				t.Fatalf("err = %v", err)
			}
			if got := e.adapter.PluginsPort.CallLog(); len(got) != 0 {
				t.Fatalf("port called: %v", got)
			}
		})
	}
}

func TestPluginService_InstallFlow(t *testing.T) {
	e := newEnv(t)
	res, err := e.app.Plugins.Install(ctx, domain.ClaudeCode, "p@m")
	if err != nil || !res.RestartHint {
		t.Fatalf("install: %+v %v", res, err)
	}
	list, err := e.app.Plugins.List(ctx, domain.ClaudeCode)
	if err != nil || len(list) != 1 {
		t.Fatalf("list: %v %v", list, err)
	}
	if res, err = e.app.Plugins.SetEnabled(ctx, domain.ClaudeCode, "p@m", false); err != nil || !res.RestartHint {
		t.Fatalf("setEnabled: %+v %v", res, err)
	}
	if res, err = e.app.Plugins.Update(ctx, domain.ClaudeCode, "p@m"); err != nil || !res.RestartHint {
		t.Fatalf("update: %+v %v", res, err)
	}
	if res, err = e.app.Plugins.Uninstall(ctx, domain.ClaudeCode, "p@m"); err != nil || !res.RestartHint {
		t.Fatalf("uninstall: %+v %v", res, err)
	}
	if _, err = e.app.Plugins.Uninstall(ctx, domain.ClaudeCode, "p@m"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("uninstall again: %v", err)
	}
}

func TestPluginService_Catalog(t *testing.T) {
	e := newEnv(t)
	e.adapter.PluginsPort.CatalogEntries = []domain.CatalogEntry{{}}
	got, err := e.app.Plugins.Catalog(ctx, domain.ClaudeCode)
	if err != nil || len(got) != 1 {
		t.Fatalf("got %v %v", got, err)
	}
}

func seedPlugins(e *env, ids ...string) {
	for _, id := range ids {
		e.adapter.PluginsPort.Plugins = append(e.adapter.PluginsPort.Plugins, domain.Plugin{ID: id, Name: id})
	}
}

func TestPluginService_UpdateAllUsesCachedReport(t *testing.T) {
	e := newEnv(t)
	seedPlugins(e, "a@m", "b@m", "c@m")
	e.cache.Report = domain.UpdateReport{Items: []domain.UpdateStatus{
		{Tool: domain.ClaudeCode, Kind: domain.KindPlugin, Ref: "a@m", State: domain.StateAvailable},
		{Tool: domain.ClaudeCode, Kind: domain.KindPlugin, Ref: "b@m", State: domain.StateUpToDate},
		{Tool: domain.Codex, Kind: domain.KindPlugin, Ref: "c@m", State: domain.StateAvailable},
		{Tool: domain.ClaudeCode, Kind: domain.KindSkill, Ref: "c@m", State: domain.StateAvailable},
	}}
	res, err := e.app.Plugins.UpdateAll(ctx, domain.ClaudeCode)
	if err != nil {
		t.Fatal(err)
	}
	if len(res) != 1 || !res[0].RestartHint {
		t.Fatalf("results = %+v", res)
	}
	var updates []string
	for _, c := range e.adapter.PluginsPort.CallLog() {
		if len(c) >= 6 && c[:6] == "Update" {
			updates = append(updates, c)
		}
	}
	if !slices.Equal(updates, []string{"Update a@m"}) {
		t.Fatalf("updates = %v", updates)
	}
}

func TestPluginService_UpdateAllStopsAtFirstError(t *testing.T) {
	e := newEnv(t)
	seedPlugins(e, "a@m", "b@m")
	e.cache.Report = domain.UpdateReport{Items: []domain.UpdateStatus{
		{Tool: domain.ClaudeCode, Kind: domain.KindPlugin, Ref: "a@m", State: domain.StateAvailable},
		{Tool: domain.ClaudeCode, Kind: domain.KindPlugin, Ref: "zz@m", State: domain.StateAvailable},
		{Tool: domain.ClaudeCode, Kind: domain.KindPlugin, Ref: "b@m", State: domain.StateAvailable},
	}}
	res, err := e.app.Plugins.UpdateAll(ctx, domain.ClaudeCode)
	if !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("err = %v", err)
	}
	if len(res) != 1 {
		t.Fatalf("results so far = %d, want 1", len(res))
	}
	if slices.Contains(e.adapter.PluginsPort.CallLog(), "Update b@m") {
		t.Fatal("continued after error")
	}
}

func TestPluginService_UpdateAllCacheError(t *testing.T) {
	e := newEnv(t)
	boom := errors.New("boom")
	e.cache.Err = map[string]error{"Load": boom}
	if _, err := e.app.Plugins.UpdateAll(ctx, domain.ClaudeCode); !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
}
