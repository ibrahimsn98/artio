package app_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/ibrahimsn98/artio/internal/domain"
)

func TestMarketplaceService_AddValidatesSource(t *testing.T) {
	cases := map[string]domain.MarketplaceSource{
		"bad type":    {Type: "nope", Value: "x"},
		"option ref":  {Type: domain.SourceGitHub, Value: "owner/repo", Ref: "--upload-pack=evil"},
		"empty value": {Type: domain.SourceGitHub},
	}
	for name, src := range cases {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			_, err := e.app.Marketplaces.Add(ctx, domain.ClaudeCode, src)
			if !errors.Is(err, domain.ErrInvalidArgument) {
				t.Fatalf("err = %v, want ErrInvalidArgument", err)
			}
			if got := e.adapter.MarketplacesPort.CallLog(); len(got) != 0 {
				t.Fatalf("port called: %v", got)
			}
		})
	}
}

func TestMarketplaceService_AddRemoveUpdate(t *testing.T) {
	e := newEnv(t)
	res, err := e.app.Marketplaces.Add(ctx, domain.ClaudeCode, domain.MarketplaceSource{Type: domain.SourceGitHub, Value: "owner/repo", Ref: "main"})
	if err != nil || !res.RestartHint {
		t.Fatalf("add: %+v %v", res, err)
	}
	list, err := e.app.Marketplaces.List(ctx, domain.ClaudeCode)
	if err != nil || len(list) != 1 {
		t.Fatalf("list: %v %v", list, err)
	}
	name := list[0].Name
	if res, err = e.app.Marketplaces.Update(ctx, domain.ClaudeCode, name); err != nil || !res.RestartHint {
		t.Fatalf("update: %+v %v", res, err)
	}
	if res, err = e.app.Marketplaces.Remove(ctx, domain.ClaudeCode, name); err != nil || !res.RestartHint {
		t.Fatalf("remove: %+v %v", res, err)
	}
	if _, err = e.app.Marketplaces.Remove(ctx, domain.ClaudeCode, name); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("remove again: %v", err)
	}
}

func TestMarketplaceService_UnsupportedNotCalled(t *testing.T) {
	e := newEnv(t)
	delete(e.adapter.Tool.Capabilities[domain.KindMarketplace], domain.ActRemove)
	_, err := e.app.Marketplaces.Remove(ctx, domain.ClaudeCode, "m")
	if !errors.Is(err, domain.ErrNotSupported) {
		t.Fatalf("err = %v", err)
	}
	if got := e.adapter.MarketplacesPort.CallLog(); len(got) != 0 {
		t.Fatalf("port called: %v", got)
	}
}

func TestMarketplaceService_NoPortNotSupported(t *testing.T) {
	e := newEnv(t)
	e.adapter.MarketplacesPort = nil
	if _, err := e.app.Marketplaces.List(ctx, domain.ClaudeCode); !errors.Is(err, domain.ErrNotSupported) {
		t.Fatalf("err = %v", err)
	}
}

func TestMarketplaceService_NotDetected(t *testing.T) {
	e := newEnv(t)
	e.adapter.Tool.Detected = false
	if _, err := e.app.Marketplaces.Update(ctx, domain.ClaudeCode, "m"); !errors.Is(err, domain.ErrToolNotDetected) {
		t.Fatalf("err = %v", err)
	}
}

func seedMarketplace(e *env, name string, src domain.MarketplaceSource) {
	e.adapter.MarketplacesPort.Marketplaces = append(e.adapter.MarketplacesPort.Marketplaces, domain.Marketplace{Name: name, Source: src})
}

func setSourceCalls(e *env) []string {
	var out []string
	for _, c := range e.adapter.MarketplacesPort.CallLog() {
		if strings.HasPrefix(c, "SetSource") {
			out = append(out, c)
		}
	}
	return out
}

var (
	oldSrc = domain.MarketplaceSource{Type: domain.SourceGitHub, Value: "owner/old"}
	newSrc = domain.MarketplaceSource{Type: domain.SourceGitHub, Value: "owner/new"}
)

func TestMarketplaceService_SetSource(t *testing.T) {
	e := newEnv(t)
	seedMarketplace(e, "m", oldSrc)
	e.cache.Report = domain.UpdateReport{Items: []domain.UpdateStatus{
		{Tool: domain.ClaudeCode, Kind: domain.KindMarketplace, Ref: "m", State: domain.StateAvailable},
		{Tool: domain.ClaudeCode, Kind: domain.KindPlugin, Ref: "p@m", State: domain.StateAvailable},
	}}
	res, err := e.app.Marketplaces.SetSource(ctx, domain.ClaudeCode, "m", newSrc)
	if err != nil || !res.RestartHint {
		t.Fatalf("set source: %+v %v", res, err)
	}
	if got := setSourceCalls(e); !slices.Equal(got, []string{"SetSource m"}) {
		t.Fatalf("calls = %v", got)
	}
	// The marketplace's old update result no longer applies; its plugins' do.
	if got := e.cache.Report.Items; len(got) != 1 || got[0].Ref != "p@m" {
		t.Fatalf("cached report = %+v, want only the plugin", got)
	}
}

func TestMarketplaceService_SetSourceRefusedBeforeTheTool(t *testing.T) {
	cases := []struct {
		name    string
		mkt     string
		src     domain.MarketplaceSource
		prep    func(*env)
		wantErr error
		want    string
	}{
		{"bad type", "m", domain.MarketplaceSource{Type: "nope", Value: "x"}, nil, domain.ErrInvalidArgument, "nope"},
		{"empty value", "m", domain.MarketplaceSource{Type: domain.SourceGitHub}, nil, domain.ErrInvalidArgument, "github"},
		{"option ref", "m", domain.MarketplaceSource{Type: domain.SourceGitHub, Value: "owner/new", Ref: "--upload-pack=evil"}, nil, domain.ErrInvalidArgument, "option"},
		{"unknown marketplace", "nope", newSrc, nil, domain.ErrNotFound, "nope"},
		{"the source it has", "m", oldSrc, nil, domain.ErrInvalidArgument, "already"},
		{"not supported", "m", newSrc, func(e *env) {
			delete(e.adapter.Tool.Capabilities[domain.KindMarketplace], domain.ActEdit)
		}, domain.ErrNotSupported, "marketplace"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t)
			seedMarketplace(e, "m", oldSrc)
			if tc.prep != nil {
				tc.prep(e)
			}
			_, err := e.app.Marketplaces.SetSource(ctx, domain.ClaudeCode, tc.mkt, tc.src)
			if !errors.Is(err, tc.wantErr) || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %v mentioning %q", err, tc.wantErr, tc.want)
			}
			if got := setSourceCalls(e); len(got) != 0 {
				t.Fatalf("port called: %v", got)
			}
		})
	}
}

func TestMarketplaceService_SetSourceChecksWhatTheToolLists(t *testing.T) {
	e := newEnv(t)
	seedMarketplace(e, "m", oldSrc)
	e.adapter.MarketplacesPort.KeepSource = true
	e.cache.Report = domain.UpdateReport{Items: []domain.UpdateStatus{
		{Tool: domain.ClaudeCode, Kind: domain.KindMarketplace, Ref: "m", State: domain.StateAvailable},
	}}
	_, err := e.app.Marketplaces.SetSource(ctx, domain.ClaudeCode, "m", newSrc)
	if !errors.Is(err, domain.ErrConflict) || !strings.Contains(err.Error(), "owner/old") {
		t.Fatalf("err = %v, want a conflict naming the source the tool lists", err)
	}
	if len(e.cache.Report.Items) != 1 {
		t.Fatalf("cached report = %+v, want it kept", e.cache.Report.Items)
	}
}

func TestMarketplaceService_SetSourceToolError(t *testing.T) {
	e := newEnv(t)
	seedMarketplace(e, "m", oldSrc)
	boom := errors.New("boom")
	e.adapter.MarketplacesPort.Err = map[string]error{"SetSource": boom}
	res, err := e.app.Marketplaces.SetSource(ctx, domain.ClaudeCode, "m", newSrc)
	if !errors.Is(err, boom) || !strings.Contains(err.Error(), `"m"`) || res.RestartHint {
		t.Fatalf("res = %+v, err = %v; want the tool's error naming the marketplace, no restart hint", res, err)
	}
}
