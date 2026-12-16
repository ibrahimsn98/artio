package app_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/ibrahimsn98/artio/internal/domain"
)

func seedSkills(e *env, skills ...domain.SkillDetail) {
	e.adapter.SkillsPort.Skills = append(e.adapter.SkillsPort.Skills, skills...)
}

func skill(name string, readOnly bool) domain.SkillDetail {
	return domain.SkillDetail{Skill: domain.Skill{Name: name, ReadOnly: readOnly}, Body: "body"}
}

func TestSkillService_GetRejectsTraversal(t *testing.T) {
	for _, name := range []string{"../x", "a/b", ".hidden", ""} {
		e := newEnv(t)
		if _, err := e.app.Skills.Get(ctx, domain.ClaudeCode, name); !errors.Is(err, domain.ErrInvalidArgument) {
			t.Fatalf("Get(%q) err = %v", name, err)
		}
		if _, err := e.app.Skills.Delete(ctx, domain.ClaudeCode, name); !errors.Is(err, domain.ErrInvalidArgument) {
			t.Fatalf("Delete(%q) err = %v", name, err)
		}
		if _, err := e.app.Skills.Update(ctx, domain.ClaudeCode, name); !errors.Is(err, domain.ErrInvalidArgument) {
			t.Fatalf("Update(%q) err = %v", name, err)
		}
		if got := e.adapter.SkillsPort.CallLog(); len(got) != 0 {
			t.Fatalf("port called: %v", got)
		}
	}
}

func TestSkillService_DeleteReadOnly(t *testing.T) {
	e := newEnv(t)
	seedSkills(e, skill("ro", true))
	_, err := e.app.Skills.Delete(ctx, domain.ClaudeCode, "ro")
	if !errors.Is(err, domain.ErrReadOnly) {
		t.Fatalf("err = %v", err)
	}
	if slices.Contains(e.adapter.SkillsPort.CallLog(), "Delete ro") {
		t.Fatal("Delete reached the port")
	}
}

func TestSkillService_DeleteAndGetAndList(t *testing.T) {
	e := newEnv(t)
	seedSkills(e, skill("a", false))
	got, err := e.app.Skills.Get(ctx, domain.ClaudeCode, "a")
	if err != nil || got.Body != "body" {
		t.Fatalf("get: %+v %v", got, err)
	}
	list, err := e.app.Skills.List(ctx, domain.ClaudeCode)
	if err != nil || len(list) != 1 {
		t.Fatalf("list: %v %v", list, err)
	}
	res, err := e.app.Skills.Delete(ctx, domain.ClaudeCode, "a")
	if err != nil || !res.RestartHint {
		t.Fatalf("delete: %+v %v", res, err)
	}
	if _, err = e.app.Skills.Delete(ctx, domain.ClaudeCode, "a"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("delete again: %v", err)
	}
}

func TestSkillService_CapabilityMapping(t *testing.T) {
	cases := []struct {
		name string
		drop domain.Action
		call func(e *env) error
	}{
		{"get", domain.ActView, func(e *env) error { _, err := e.app.Skills.Get(ctx, domain.ClaudeCode, "a"); return err }},
		{"delete", domain.ActRemove, func(e *env) error { _, err := e.app.Skills.Delete(ctx, domain.ClaudeCode, "a"); return err }},
		{"update", domain.ActUpdate, func(e *env) error { _, err := e.app.Skills.Update(ctx, domain.ClaudeCode, "a"); return err }},
		{"updateAll", domain.ActUpdate, func(e *env) error { _, err := e.app.Skills.UpdateAll(ctx, domain.ClaudeCode); return err }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			seedSkills(e, skill("a", false))
			delete(e.adapter.Tool.Capabilities[domain.KindSkill], c.drop)
			if err := c.call(e); !errors.Is(err, domain.ErrNotSupported) {
				t.Fatalf("err = %v", err)
			}
			if got := e.adapter.SkillsPort.CallLog(); len(got) != 0 {
				t.Fatalf("port called: %v", got)
			}
		})
	}
}

func TestSkillService_UpdateAllUsesCachedReport(t *testing.T) {
	e := newEnv(t)
	seedSkills(e, skill("a", false), skill("b", false))
	e.cache.Report = domain.UpdateReport{Items: []domain.UpdateStatus{
		{Tool: domain.ClaudeCode, Kind: domain.KindSkill, Ref: "a", State: domain.StateAvailable},
		{Tool: domain.ClaudeCode, Kind: domain.KindSkill, Ref: "b", State: domain.StateUpToDate},
		{Tool: domain.ClaudeCode, Kind: domain.KindPlugin, Ref: "b", State: domain.StateAvailable},
	}}
	res, err := e.app.Skills.UpdateAll(ctx, domain.ClaudeCode)
	if err != nil || len(res) != 1 || !res[0].RestartHint {
		t.Fatalf("res = %+v err = %v", res, err)
	}
	var n int
	for _, c := range e.adapter.SkillsPort.CallLog() {
		if strings.HasPrefix(c, "Update ") {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("updates = %d", n)
	}
}
