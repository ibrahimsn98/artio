package app_test

import (
	"errors"
	"testing"

	"github.com/ibrahimsn98/artio/internal/app"
	"github.com/ibrahimsn98/artio/internal/app/apptest"
	"github.com/ibrahimsn98/artio/internal/domain"
)

func TestToolService_ListIncludesUndetected(t *testing.T) {
	a := &apptest.FakeAdapter{Tool: domain.Tool{ID: domain.ClaudeCode, Detected: true}}
	b := &apptest.FakeAdapter{Tool: domain.Tool{ID: domain.Codex}}
	a2 := app.New(app.NewRegistry(b, a), &apptest.FakeSettingsStore{}, &apptest.FakeUpdateCache{}, apptest.FixedClock{})
	got, err := a2.Tools.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].ID != domain.ClaudeCode || got[1].ID != domain.Codex || got[1].Detected {
		t.Fatalf("got %+v", got)
	}
}

func TestToolService_Get(t *testing.T) {
	e := newEnv(t)
	got, err := e.app.Tools.Get(ctx, domain.ClaudeCode)
	if err != nil || got.ID != domain.ClaudeCode {
		t.Fatalf("got %+v, %v", got, err)
	}
	if _, err := e.app.Tools.Get(ctx, domain.Pi); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}

func TestToolService_ListInfoError(t *testing.T) {
	boom := errors.New("boom")
	a := &apptest.FakeAdapter{Tool: domain.Tool{ID: domain.Codex}, InfoErr: boom}
	s := app.New(app.NewRegistry(a), nil, nil, nil)
	if _, err := s.Tools.List(ctx); !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
}
