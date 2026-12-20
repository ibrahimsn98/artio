package app_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/ibrahimsn98/artio/internal/app"
	"github.com/ibrahimsn98/artio/internal/app/apptest"
	"github.com/ibrahimsn98/artio/internal/app/port"
	"github.com/ibrahimsn98/artio/internal/domain"
)

var updNow = time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)

func updAdapter(id domain.ToolID, detected bool, items ...domain.UpdateStatus) *apptest.FakeAdapter {
	return &apptest.FakeAdapter{
		Tool:        domain.Tool{ID: id, Detected: detected},
		UpdatesPort: &apptest.FakeUpdates{Statuses: items},
	}
}

func updSvc(cache *apptest.FakeUpdateCache, st *apptest.FakeSettingsStore, ads ...*apptest.FakeAdapter) *app.App {
	var list []port.ToolAdapter
	for _, a := range ads {
		list = append(list, a)
	}
	return app.New(app.NewRegistry(list...), st, cache, apptest.FixedClock{T: updNow})
}

func item(tool domain.ToolID, ref string) domain.UpdateStatus {
	return domain.UpdateStatus{Tool: tool, Kind: domain.KindPlugin, Ref: ref, State: domain.StateAvailable}
}

func TestUpdateService_CheckMergesAndSaves(t *testing.T) {
	cache := &apptest.FakeUpdateCache{}
	st := &apptest.FakeSettingsStore{Settings: domain.DefaultSettings()}
	a := updSvc(cache, st, updAdapter(domain.ClaudeCode, true, item(domain.ClaudeCode, "a")), updAdapter(domain.Codex, true, item(domain.Codex, "b")))
	rep, err := a.Updates.Check(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Items) != 2 || !rep.CheckedAt.Equal(updNow) {
		t.Fatalf("report = %+v", rep)
	}
	if rep.Items[0].Tool != domain.ClaudeCode || rep.Items[1].Tool != domain.Codex {
		t.Fatalf("order = %+v", rep.Items)
	}
	for _, it := range rep.Items {
		if !it.CheckedAt.Equal(updNow) {
			t.Fatalf("item CheckedAt = %v", it.CheckedAt)
		}
	}
	if len(cache.Report.Items) != 2 || !cache.Report.CheckedAt.Equal(updNow) {
		t.Fatalf("saved = %+v", cache.Report)
	}
}

func TestUpdateService_OneToolErrorIsolated(t *testing.T) {
	cache := &apptest.FakeUpdateCache{}
	bad := updAdapter(domain.ClaudeCode, true)
	bad.UpdatesPort.Err = map[string]error{"Check": errors.New("boom")}
	a := updSvc(cache, &apptest.FakeSettingsStore{Settings: domain.DefaultSettings()}, bad, updAdapter(domain.Codex, true, item(domain.Codex, "b")))
	rep, err := a.Updates.Check(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Items) != 2 {
		t.Fatalf("items = %+v", rep.Items)
	}
	e := rep.Items[0]
	if e.Tool != domain.ClaudeCode || e.State != domain.StateError || e.Kind != "" || e.Error != "boom" || !e.CheckedAt.Equal(updNow) {
		t.Fatalf("error item = %+v", e)
	}
	if rep.Items[1].State != domain.StateAvailable {
		t.Fatalf("other = %+v", rep.Items[1])
	}
}

func TestUpdateService_CheckSubsetKeepsOthers(t *testing.T) {
	old := time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC)
	cache := &apptest.FakeUpdateCache{Report: domain.UpdateReport{CheckedAt: old, Items: []domain.UpdateStatus{item(domain.ClaudeCode, "old"), item(domain.Codex, "keep")}}}
	cc := updAdapter(domain.ClaudeCode, true, item(domain.ClaudeCode, "new"))
	cx := updAdapter(domain.Codex, true)
	a := updSvc(cache, &apptest.FakeSettingsStore{Settings: domain.DefaultSettings()}, cc, cx)
	rep, err := a.Updates.Check(ctx, domain.ClaudeCode)
	if err != nil {
		t.Fatal(err)
	}
	if len(cx.UpdatesPort.CallLog()) != 0 {
		t.Fatal("codex checked")
	}
	refs := map[string]bool{}
	for _, it := range rep.Items {
		refs[it.Ref] = true
	}
	if len(rep.Items) != 2 || !refs["new"] || !refs["keep"] || refs["old"] {
		t.Fatalf("items = %+v", rep.Items)
	}
	// Codex was not checked, so the report is as old as before.
	if !rep.CheckedAt.Equal(old) || !cache.Report.CheckedAt.Equal(old) {
		t.Fatalf("CheckedAt = %v, saved %v", rep.CheckedAt, cache.Report.CheckedAt)
	}
	if got := rep.For(domain.ClaudeCode).CheckedAt; !got.Equal(updNow) {
		t.Fatalf("claude-code checked at %v", got)
	}
}

// Checking one tool must not put off the automatic check of the others.
func TestUpdateService_CheckSubsetStaysStale(t *testing.T) {
	st := &apptest.FakeSettingsStore{Settings: domain.DefaultSettings()}
	cc := updAdapter(domain.ClaudeCode, true, item(domain.ClaudeCode, "a"))
	cx := updAdapter(domain.Codex, true, item(domain.Codex, "b"))
	a := updSvc(&apptest.FakeUpdateCache{}, st, cc, cx)
	rep, err := a.Updates.Check(ctx, domain.ClaudeCode)
	if err != nil {
		t.Fatal(err)
	}
	if stale, err := a.Updates.Stale(ctx, rep); err != nil || !stale {
		t.Fatalf("report: stale=%v err=%v", stale, err)
	}
	if stale, err := a.Updates.Stale(ctx, rep.For(domain.ClaudeCode)); err != nil || stale {
		t.Fatalf("claude-code: stale=%v err=%v", stale, err)
	}
	if _, checked, err := a.Updates.CheckIfStale(ctx); err != nil || !checked || len(cx.UpdatesPort.CallLog()) != 1 {
		t.Fatalf("checked=%v err=%v codex=%v", checked, err, cx.UpdatesPort.CallLog())
	}
}

func TestUpdateService_CheckIfStale(t *testing.T) {
	st := &apptest.FakeSettingsStore{Settings: domain.DefaultSettings()}
	ad := updAdapter(domain.ClaudeCode, true, item(domain.ClaudeCode, "a"))
	fresh := updNow.Add(-time.Hour)
	cache := &apptest.FakeUpdateCache{Report: domain.UpdateReport{CheckedAt: fresh}}
	a := updSvc(cache, st, ad)
	rep, checked, err := a.Updates.CheckIfStale(ctx)
	if err != nil || checked || !rep.CheckedAt.Equal(fresh) || len(ad.UpdatesPort.CallLog()) != 0 {
		t.Fatalf("fresh: %+v %v %v", rep, checked, err)
	}
	cache.Report = domain.UpdateReport{CheckedAt: updNow.Add(-24 * time.Hour)}
	rep, checked, err = a.Updates.CheckIfStale(ctx)
	if err != nil || !checked || !rep.CheckedAt.Equal(updNow) || len(rep.Items) != 1 {
		t.Fatalf("stale: %+v %v %v", rep, checked, err)
	}
}

func TestUpdateService_Report(t *testing.T) {
	cache := &apptest.FakeUpdateCache{}
	st := &apptest.FakeSettingsStore{Settings: domain.DefaultSettings()}
	a := updSvc(cache, st, updAdapter(domain.ClaudeCode, true))
	_, stale, err := a.Updates.Report(ctx)
	if err != nil || !stale {
		t.Fatalf("empty: stale=%v err=%v", stale, err)
	}
	cache.Report.CheckedAt = updNow.Add(-time.Minute)
	_, stale, _ = a.Updates.Report(ctx)
	if stale {
		t.Fatal("should be fresh")
	}
	st.Err = map[string]error{"Load": errors.New("nope")}
	if _, _, err := a.Updates.Report(ctx); err == nil {
		t.Fatal("want settings error")
	}
	if _, err := a.Updates.Stale(ctx, cache.Report); err == nil {
		t.Fatal("want settings error")
	}
}

func TestUpdateService_SkipsUndetected(t *testing.T) {
	cache := &apptest.FakeUpdateCache{}
	un := updAdapter(domain.Codex, false, item(domain.Codex, "x"))
	broken := updAdapter(domain.Pi, true)
	broken.InfoErr = errors.New("info")
	a := updSvc(cache, &apptest.FakeSettingsStore{Settings: domain.DefaultSettings()}, updAdapter(domain.ClaudeCode, true, item(domain.ClaudeCode, "a")), un, broken)
	rep, err := a.Updates.Check(ctx)
	if err != nil || len(rep.Items) != 1 || len(un.UpdatesPort.CallLog()) != 0 {
		t.Fatalf("%+v %v", rep, err)
	}
	_, err = a.Updates.Check(ctx, domain.Codex)
	if !errors.Is(err, domain.ErrToolNotDetected) {
		t.Fatalf("err = %v", err)
	}
	_, err = a.Updates.Check(ctx, domain.OpenCode)
	if !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("err = %v", err)
	}
}

func TestUpdateService_NilUpdatesPortAndCancel(t *testing.T) {
	cache := &apptest.FakeUpdateCache{}
	np := &apptest.FakeAdapter{Tool: domain.Tool{ID: domain.ClaudeCode, Detected: true}}
	a := updSvc(cache, &apptest.FakeSettingsStore{Settings: domain.DefaultSettings()}, np)
	rep, err := a.Updates.Check(ctx)
	if err != nil || len(rep.Items) != 0 {
		t.Fatalf("%+v %v", rep, err)
	}
	cache.Calls = nil
	c, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := a.Updates.Check(c); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
	for _, call := range cache.CallLog() {
		if call == "Save" {
			t.Fatal("saved after cancel")
		}
	}
}
