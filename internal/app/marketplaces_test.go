package app_test

import (
	"errors"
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
