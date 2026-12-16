package domain

import (
	"fmt"
	"strings"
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
