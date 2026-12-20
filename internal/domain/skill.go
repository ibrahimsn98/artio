package domain

import (
	"fmt"
	"strings"
	"time"
)

// SkillOrigin says where a skill came from.
type SkillOrigin string

// Known skill origins.
const (
	OriginUser   SkillOrigin = "user"
	OriginPlugin SkillOrigin = "plugin"
	OriginShared SkillOrigin = "shared"
	OriginSystem SkillOrigin = "system"
)

// SkillSource records where an installed skill was fetched from.
type SkillSource struct {
	Repo   string
	URL    string
	Commit string
}

// Usage is what a tool recorded about the use of a skill.
type Usage struct {
	LastUsed time.Time
	// Count is the number of uses, at least 1.
	Count int
}

// Skill is an installed skill.
type Skill struct {
	Name        string
	Description string
	Path        string
	// Target is the symlink target when Symlink is true.
	Target   string
	PluginID string
	Origin   SkillOrigin
	Source   *SkillSource
	Symlink  bool
	ReadOnly bool
	// Enabled is nil when the tool has no enabled state.
	Enabled *bool
	Scope   Scope
	// Usage is nil when the tool has no record of a use. That is not proof
	// that the skill was never used.
	Usage *Usage
}

// SkillDetail is a skill with its parsed SKILL.md.
type SkillDetail struct {
	Skill
	Frontmatter map[string]any
	Body        string
}

// ValidateSkillName rejects names that could escape the skills directory.
func ValidateSkillName(name string) error {
	if name == "" || strings.ContainsAny(name, `/\`) || strings.Contains(name, "..") || strings.HasPrefix(name, ".") {
		return fmt.Errorf("%w: skill name %q", ErrInvalidArgument, name)
	}
	return nil
}
