package app_test

import (
	"context"
	"testing"
	"time"

	"github.com/ibrahimsn98/artio/internal/app"
	"github.com/ibrahimsn98/artio/internal/app/apptest"
	"github.com/ibrahimsn98/artio/internal/domain"
)

var ctx = context.Background()

// capsAll marks every action of every kind as supported.
func capsAll() domain.Capabilities {
	c := domain.Capabilities{}
	for _, k := range []domain.ResourceKind{domain.KindMarketplace, domain.KindPlugin, domain.KindSkill, domain.KindMCP} {
		c[k] = map[domain.Action]domain.Capability{}
		for _, a := range []domain.Action{domain.ActList, domain.ActView, domain.ActAdd, domain.ActEdit, domain.ActRemove, domain.ActEnable, domain.ActDisable, domain.ActUpdate} {
			c[k][a] = domain.Capability{Supported: true}
		}
	}
	return c
}

type env struct {
	app      *app.App
	adapter  *apptest.FakeAdapter
	settings *apptest.FakeSettingsStore
	cache    *apptest.FakeUpdateCache
}

// newEnv builds an App over one detected claude-code fake with all ports and capabilities.
func newEnv(t *testing.T) *env {
	t.Helper()
	ad := &apptest.FakeAdapter{
		Tool:             domain.Tool{ID: domain.ClaudeCode, Name: "Claude Code", Detected: true, Capabilities: capsAll()},
		MarketplacesPort: &apptest.FakeMarketplaces{},
		PluginsPort:      &apptest.FakePlugins{},
		SkillsPort:       &apptest.FakeSkills{},
		MCPPort:          &apptest.FakeMCP{},
		UpdatesPort:      &apptest.FakeUpdates{},
	}
	st := &apptest.FakeSettingsStore{Settings: domain.DefaultSettings(), FilePath: "/cfg/config.json"}
	cache := &apptest.FakeUpdateCache{}
	clock := apptest.FixedClock{T: time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)}
	return &env{app: app.New(app.NewRegistry(ad), st, cache, clock), adapter: ad, settings: st, cache: cache}
}
