package app

import (
	"context"
	"fmt"

	"github.com/ibrahimsn98/artio/internal/app/port"
	"github.com/ibrahimsn98/artio/internal/domain"
)

// SkillService manages skills.
type SkillService struct {
	reg   *Registry
	cache port.UpdateCache
}

func (s *SkillService) port(ctx context.Context, id domain.ToolID) (port.SkillPort, error) {
	return resolvePort(ctx, s.reg, id, func(a port.ToolAdapter) port.SkillPort { return a.Skills() })
}

// prepare validates the name, checks the capability and resolves the port.
func (s *SkillService) prepare(ctx context.Context, id domain.ToolID, name string, action domain.Action) (port.SkillPort, error) {
	if err := domain.ValidateSkillName(name); err != nil {
		return nil, err
	}
	if err := requireCap(ctx, s.reg, id, domain.KindSkill, action); err != nil {
		return nil, err
	}
	return s.port(ctx, id)
}

// List returns the installed skills.
func (s *SkillService) List(ctx context.Context, id domain.ToolID) ([]domain.Skill, error) {
	p, err := s.port(ctx, id)
	if err != nil {
		return nil, err
	}
	return p.List(ctx)
}

// Get returns a skill with its parsed SKILL.md.
func (s *SkillService) Get(ctx context.Context, id domain.ToolID, name string) (domain.SkillDetail, error) {
	p, err := s.prepare(ctx, id, name, domain.ActView)
	if err != nil {
		return domain.SkillDetail{}, err
	}
	d, err := p.Get(ctx, name)
	if err != nil {
		return domain.SkillDetail{}, fmt.Errorf("skill %q: %w", name, err)
	}
	return d, nil
}

// Delete removes a skill and drops it from the cached update report.
// Read-only skills yield domain.ErrReadOnly.
func (s *SkillService) Delete(ctx context.Context, id domain.ToolID, name string) (domain.OpResult, error) {
	p, err := s.prepare(ctx, id, name, domain.ActRemove)
	if err != nil {
		return domain.OpResult{}, err
	}
	d, err := p.Get(ctx, name)
	if err != nil {
		return domain.OpResult{}, fmt.Errorf("delete skill %q: %w", name, err)
	}
	if d.ReadOnly {
		return domain.OpResult{}, fmt.Errorf("skill %q: %w", name, domain.ErrReadOnly)
	}
	res, err := p.Delete(ctx, name)
	if err != nil {
		return res, fmt.Errorf("delete skill %q: %w", name, err)
	}
	forgetUpdate(ctx, s.cache, id, domain.KindSkill, name)
	return withRestartHint(res, nil)
}

// Update updates a skill from its source and drops it from the cached
// update report.
func (s *SkillService) Update(ctx context.Context, id domain.ToolID, name string) (domain.OpResult, error) {
	p, err := s.prepare(ctx, id, name, domain.ActUpdate)
	if err != nil {
		return domain.OpResult{}, err
	}
	res, err := p.Update(ctx, name)
	if err != nil {
		return res, fmt.Errorf("update skill %q: %w", name, err)
	}
	forgetUpdate(ctx, s.cache, id, domain.KindSkill, name)
	return withRestartHint(res, nil)
}

// UpdateAll updates every skill the cached report marks as available. It
// stops at the first error and returns the results gathered so far.
func (s *SkillService) UpdateAll(ctx context.Context, id domain.ToolID) ([]domain.OpResult, error) {
	if err := requireCap(ctx, s.reg, id, domain.KindSkill, domain.ActUpdate); err != nil {
		return nil, err
	}
	refs, err := availableRefs(ctx, s.cache, id, domain.KindSkill)
	if err != nil {
		return nil, err
	}
	var results []domain.OpResult
	for _, ref := range refs {
		res, err := s.Update(ctx, id, ref)
		if err != nil {
			return results, err
		}
		results = append(results, res)
	}
	return results, nil
}
