package domain

import (
	"slices"
	"time"
)

// UpdateState is the outcome of an update check for one resource.
type UpdateState string

// Known update states.
const (
	StateUpToDate  UpdateState = "up-to-date"
	StateAvailable UpdateState = "available"
	StateUnknown   UpdateState = "unknown"
	StateError     UpdateState = "error"
)

// UpdateStatus is the update state of one resource.
type UpdateStatus struct {
	Tool ToolID
	Kind ResourceKind
	// Ref is the identifier the matching port method takes: the plugin ID for
	// KindPlugin, the marketplace name for KindMarketplace, the skill name for KindSkill.
	Ref       string
	Current   string
	Latest    string
	State     UpdateState
	CheckedAt time.Time
	Error     string
}

// UpdateReport is a set of update statuses with the time they were checked.
type UpdateReport struct {
	CheckedAt time.Time
	Items     []UpdateStatus
}

// Stale reports whether the report is older than window; a zero CheckedAt is always stale.
func (r UpdateReport) Stale(now time.Time, window time.Duration) bool {
	if r.CheckedAt.IsZero() {
		return true
	}
	return now.Sub(r.CheckedAt) > window
}

// Without returns a copy without tool's kind item for ref; other items, and
// CheckedAt, are kept.
func (r UpdateReport) Without(tool ToolID, kind ResourceKind, ref string) UpdateReport {
	out := r
	out.Items = slices.DeleteFunc(slices.Clone(r.Items), func(it UpdateStatus) bool {
		return it.Tool == tool && it.Kind == kind && it.Ref == ref
	})
	return out
}

// Replace returns a copy with tool's items swapped for items; other tools' items are kept.
func (r UpdateReport) Replace(tool ToolID, items []UpdateStatus) UpdateReport {
	out := r
	out.Items = make([]UpdateStatus, 0, len(r.Items)+len(items))
	for _, it := range r.Items {
		if it.Tool != tool {
			out.Items = append(out.Items, it)
		}
	}
	out.Items = append(out.Items, slices.Clone(items)...)
	return out
}
