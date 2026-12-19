package app_test

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/ibrahimsn98/artio/internal/domain"
)

var checkedAt = time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC)

func seedMarketplaces(e *env, names ...string) {
	for _, n := range names {
		e.adapter.MarketplacesPort.Marketplaces = append(e.adapter.MarketplacesPort.Marketplaces, domain.Marketplace{Name: n})
	}
}

// seedReport caches an available update for ref of every kind, for
// claude-code and codex, plus an unrelated claude-code plugin.
func seedReport(e *env, ref string) {
	var items []domain.UpdateStatus
	for _, tool := range []domain.ToolID{domain.ClaudeCode, domain.Codex} {
		for _, kind := range []domain.ResourceKind{domain.KindMarketplace, domain.KindPlugin, domain.KindSkill} {
			items = append(items, domain.UpdateStatus{Tool: tool, Kind: kind, Ref: ref, State: domain.StateAvailable})
		}
	}
	items = append(items, domain.UpdateStatus{Tool: domain.ClaudeCode, Kind: domain.KindPlugin, Ref: "other", State: domain.StateAvailable})
	e.cache.Report = domain.UpdateReport{CheckedAt: checkedAt, Items: items}
}

// without is the seeded report minus claude-code's kind item.
func without(e *env, kind domain.ResourceKind, ref string) []domain.UpdateStatus {
	var out []domain.UpdateStatus
	for _, it := range e.cache.Report.Items {
		if it.Tool != domain.ClaudeCode || it.Kind != kind || it.Ref != ref {
			out = append(out, it)
		}
	}
	return out
}

// A successful update, uninstall, remove or delete drops the item from the
// cached update report, so the report stops offering what was just done;
// nothing else in the report changes.
func TestServices_SuccessDropsCachedUpdate(t *testing.T) {
	cases := []struct {
		name string
		kind domain.ResourceKind
		ref  string
		seed func(*env)
		run  func(*env) (domain.OpResult, error)
	}{
		{"plugin update", domain.KindPlugin, "a@m", func(e *env) { seedPlugins(e, "a@m") },
			func(e *env) (domain.OpResult, error) { return e.app.Plugins.Update(ctx, domain.ClaudeCode, "a@m") }},
		{"plugin uninstall", domain.KindPlugin, "a@m", func(e *env) { seedPlugins(e, "a@m") },
			func(e *env) (domain.OpResult, error) { return e.app.Plugins.Uninstall(ctx, domain.ClaudeCode, "a@m") }},
		{"skill update", domain.KindSkill, "a", func(e *env) { seedSkills(e, skill("a", false)) },
			func(e *env) (domain.OpResult, error) { return e.app.Skills.Update(ctx, domain.ClaudeCode, "a") }},
		{"skill delete", domain.KindSkill, "a", func(e *env) { seedSkills(e, skill("a", false)) },
			func(e *env) (domain.OpResult, error) { return e.app.Skills.Delete(ctx, domain.ClaudeCode, "a") }},
		{"marketplace update", domain.KindMarketplace, "m", func(e *env) { seedMarketplaces(e, "m") },
			func(e *env) (domain.OpResult, error) { return e.app.Marketplaces.Update(ctx, domain.ClaudeCode, "m") }},
		{"marketplace remove", domain.KindMarketplace, "m", func(e *env) { seedMarketplaces(e, "m") },
			func(e *env) (domain.OpResult, error) { return e.app.Marketplaces.Remove(ctx, domain.ClaudeCode, "m") }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			c.seed(e)
			seedReport(e, c.ref)
			want := without(e, c.kind, c.ref)
			if _, err := c.run(e); err != nil {
				t.Fatal(err)
			}
			if got := e.cache.Report; !reflect.DeepEqual(got.Items, want) || !got.CheckedAt.Equal(checkedAt) {
				t.Fatalf("cached report = %+v\nwant items %+v", got, want)
			}
		})
	}
}

// Updating a plugin refreshes its marketplace too, so both leave the report.
// What else that marketplace offers is still to be updated.
func TestPluginService_UpdateDropsItsMarketplace(t *testing.T) {
	item := func(tool domain.ToolID, kind domain.ResourceKind, ref string) domain.UpdateStatus {
		return domain.UpdateStatus{Tool: tool, Kind: kind, Ref: ref, State: domain.StateAvailable}
	}
	plugin, mkt := item(domain.ClaudeCode, domain.KindPlugin, "a@m"), item(domain.ClaudeCode, domain.KindMarketplace, "m")
	rest := []domain.UpdateStatus{
		item(domain.ClaudeCode, domain.KindPlugin, "b@m"),
		item(domain.ClaudeCode, domain.KindMarketplace, "other"),
		item(domain.ClaudeCode, domain.KindSkill, "m"),
		item(domain.OMP, domain.KindMarketplace, "m"),
	}
	update := func(e *env) error { _, err := e.app.Plugins.Update(ctx, domain.ClaudeCode, "a@m"); return err }
	for _, tt := range []struct {
		name string
		run  func(e *env) error
		want []domain.UpdateStatus
	}{
		{"update", update, rest},
		{"failed update", func(e *env) error {
			e.adapter.PluginsPort.Err = map[string]error{"Update": errors.New("boom")}
			if update(e) == nil {
				return errors.New("want the port's error")
			}
			return nil
		}, append([]domain.UpdateStatus{plugin, mkt}, rest...)},
		// Uninstalling refreshes nothing.
		{"uninstall", func(e *env) error {
			_, err := e.app.Plugins.Uninstall(ctx, domain.ClaudeCode, "a@m")
			return err
		}, append([]domain.UpdateStatus{mkt}, rest...)},
	} {
		t.Run(tt.name, func(t *testing.T) {
			e := newEnv(t)
			seedPlugins(e, "a@m")
			e.cache.Report = domain.UpdateReport{CheckedAt: checkedAt, Items: append([]domain.UpdateStatus{plugin, mkt}, rest...)}
			if err := tt.run(e); err != nil {
				t.Fatal(err)
			}
			if got := e.cache.Report; !reflect.DeepEqual(got.Items, tt.want) || !got.CheckedAt.Equal(checkedAt) {
				t.Fatalf("cached report = %+v\nwant items %+v", got, tt.want)
			}
		})
	}
}

// A failed operation leaves the cached report alone.
func TestServices_FailureKeepsCachedUpdate(t *testing.T) {
	e := newEnv(t)
	seedPlugins(e, "a@m")
	seedReport(e, "a@m")
	before := e.cache.Report
	e.adapter.PluginsPort.Err = map[string]error{"Update": errors.New("boom")}
	if _, err := e.app.Plugins.Update(ctx, domain.ClaudeCode, "a@m"); err == nil {
		t.Fatal("want the port's error")
	}
	if !reflect.DeepEqual(e.cache.Report, before) {
		t.Fatalf("cached report changed: %+v", e.cache.Report)
	}
}

// The cache is disposable: failing to load or save it never turns a
// successful operation into an error.
func TestServices_CacheFailureKeepsSuccess(t *testing.T) {
	for _, method := range []string{"Load", "Save"} {
		t.Run(method, func(t *testing.T) {
			e := newEnv(t)
			seedPlugins(e, "a@m")
			seedReport(e, "a@m")
			e.cache.Err = map[string]error{method: errors.New("disk full")}
			res, err := e.app.Plugins.Update(ctx, domain.ClaudeCode, "a@m")
			if err != nil || !res.RestartHint {
				t.Fatalf("res = %+v err = %v, want success", res, err)
			}
		})
	}
}

// --all stops re-running finished updates: a second run finds nothing left.
func TestPluginService_UpdateAllDropsFinished(t *testing.T) {
	e := newEnv(t)
	seedPlugins(e, "a@m", "b@m")
	e.cache.Report = domain.UpdateReport{Items: []domain.UpdateStatus{
		{Tool: domain.ClaudeCode, Kind: domain.KindPlugin, Ref: "a@m", State: domain.StateAvailable},
		{Tool: domain.ClaudeCode, Kind: domain.KindPlugin, Ref: "b@m", State: domain.StateAvailable},
	}}
	if res, err := e.app.Plugins.UpdateAll(ctx, domain.ClaudeCode); err != nil || len(res) != 2 {
		t.Fatalf("first run: %+v %v", res, err)
	}
	if res, err := e.app.Plugins.UpdateAll(ctx, domain.ClaudeCode); err != nil || len(res) != 0 {
		t.Fatalf("second run: %+v %v, want nothing left", res, err)
	}
}
