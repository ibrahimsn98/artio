package domain

import "fmt"

// ToolID identifies a supported coding agent.
type ToolID string

// Supported tool identifiers.
const (
	ClaudeCode ToolID = "claude-code"
	Codex      ToolID = "codex"
	OMP        ToolID = "omp"
	OpenCode   ToolID = "opencode"
	Pi         ToolID = "pi"
)

// AllToolIDs returns every supported tool in display order.
func AllToolIDs() []ToolID {
	return []ToolID{ClaudeCode, Codex, OMP, OpenCode, Pi}
}

// ParseToolID validates s as a known tool identifier.
func ParseToolID(s string) (ToolID, error) {
	for _, id := range AllToolIDs() {
		if string(id) == s {
			return id, nil
		}
	}
	return "", fmt.Errorf("%w: unknown tool %q", ErrInvalidArgument, s)
}

// DisplayName returns the human-readable tool name.
func (id ToolID) DisplayName() string {
	switch id {
	case ClaudeCode:
		return "Claude Code"
	case Codex:
		return "Codex"
	case OMP:
		return "OMP"
	case OpenCode:
		return "OpenCode"
	case Pi:
		return "Pi"
	}
	return string(id)
}

// Tool describes a detected (or missing) coding agent installation.
type Tool struct {
	ID           ToolID
	Name         string
	ConfigDir    string
	Binary       string
	Version      string
	Detected     bool
	Capabilities Capabilities
}
