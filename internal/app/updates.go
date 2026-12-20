package app

import (
	"context"
	"fmt"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/ibrahimsn98/artio/internal/app/port"
	"github.com/ibrahimsn98/artio/internal/domain"
)

// updateParallelism bounds concurrent per-tool update checks.
const updateParallelism = 4

// UpdateService checks for and reports available updates.
type UpdateService struct {
	reg      *Registry
	settings port.SettingsStore
	cache    port.UpdateCache
	clock    port.Clock
}

// Report returns the cached update report and whether it is stale.
func (s *UpdateService) Report(ctx context.Context) (domain.UpdateReport, bool, error) {
	report, err := s.cache.Load(ctx)
	if err != nil {
		return domain.UpdateReport{}, false, fmt.Errorf("load update report: %w", err)
	}
	stale, err := s.Stale(ctx, report)
	if err != nil {
		return domain.UpdateReport{}, false, err
	}
	return report, stale, nil
}

// Stale reports whether report is older than the settings allow.
func (s *UpdateService) Stale(ctx context.Context, report domain.UpdateReport) (bool, error) {
	set, err := s.settings.Load(ctx)
	if err != nil {
		return false, fmt.Errorf("load settings: %w", err)
	}
	return report.Stale(s.clock.Now(), time.Duration(set.UpdateStaleAfter)), nil
}

// CheckIfStale runs Check only when the cached report is stale. The bool
// reports whether a check ran.
func (s *UpdateService) CheckIfStale(ctx context.Context) (domain.UpdateReport, bool, error) {
	report, stale, err := s.Report(ctx)
	if err != nil {
		return domain.UpdateReport{}, false, err
	}
	if !stale {
		return report, false, nil
	}
	report, err = s.Check(ctx)
	if err != nil {
		return domain.UpdateReport{}, false, err
	}
	return report, true, nil
}

// Check queries the update source of each requested tool (all detected tools
// when ids is empty), merges the results into the cached report and saves it.
// Only a check of all tools makes the whole report current: after a check of
// some, the others are as old as before and the report may still be stale.
// A tool whose check fails gets a single error item; Check itself still
// succeeds.
func (s *UpdateService) Check(ctx context.Context, ids ...domain.ToolID) (domain.UpdateReport, error) {
	targets, err := s.targets(ctx, ids)
	if err != nil {
		return domain.UpdateReport{}, err
	}
	now := s.clock.Now()
	results := make([][]domain.UpdateStatus, len(targets))

	var g errgroup.Group
	g.SetLimit(updateParallelism)
	for i, a := range targets {
		g.Go(func() error {
			results[i] = checkTool(ctx, a, now)
			return nil
		})
	}
	_ = g.Wait()
	if err := ctx.Err(); err != nil {
		return domain.UpdateReport{}, err
	}

	report, err := s.cache.Load(ctx)
	if err != nil {
		report = domain.UpdateReport{}
	}
	for i, a := range targets {
		report = report.Replace(a.ID(), results[i])
	}
	if len(ids) == 0 {
		report.CheckedAt = now
	}
	if err := s.cache.Save(ctx, report); err != nil {
		return domain.UpdateReport{}, fmt.Errorf("save update report: %w", err)
	}
	return report, nil
}

// targets resolves ids (or every detected tool) to adapters in registry order.
func (s *UpdateService) targets(ctx context.Context, ids []domain.ToolID) ([]port.ToolAdapter, error) {
	if len(ids) == 0 {
		var out []port.ToolAdapter
		for _, a := range s.reg.All() {
			if info, err := a.Info(ctx); err == nil && info.Detected {
				out = append(out, a)
			}
		}
		return out, nil
	}
	want := make(map[domain.ToolID]bool, len(ids))
	for _, id := range ids {
		a, err := s.reg.Get(id)
		if err != nil {
			return nil, err
		}
		info, err := a.Info(ctx)
		if err != nil {
			return nil, err
		}
		if !info.Detected {
			return nil, fmt.Errorf("tool %q: %w", id, domain.ErrToolNotDetected)
		}
		want[id] = true
	}
	var out []port.ToolAdapter
	for _, a := range s.reg.All() {
		if want[a.ID()] {
			out = append(out, a)
		}
	}
	return out, nil
}

// checkTool runs one adapter's update check, turning a failure into an error item.
func checkTool(ctx context.Context, a port.ToolAdapter, now time.Time) []domain.UpdateStatus {
	up := a.Updates()
	if up == nil {
		return nil
	}
	items, err := up.Check(ctx)
	if err != nil {
		return []domain.UpdateStatus{{Tool: a.ID(), State: domain.StateError, Error: err.Error(), CheckedAt: now}}
	}
	out := make([]domain.UpdateStatus, len(items))
	for i, it := range items {
		if it.CheckedAt.IsZero() {
			it.CheckedAt = now
		}
		out[i] = it
	}
	return out
}
