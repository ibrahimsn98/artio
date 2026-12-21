package shared

import (
	"path/filepath"

	"github.com/ibrahimsn98/artio/internal/domain"
)

// SharedSkillUpdateCommand is the display template of UpdateSharedSkill.
const SharedSkillUpdateCommand = "npx --yes skills@1 update -g <name>"

// CLI returns a supported capability carried out by a tool command; command
// is the display template shown in confirm prompts.
func CLI(command string) domain.Capability {
	return domain.Capability{Supported: true, Via: domain.ViaCLI, Command: command}
}

// CLIEditing is CLI for an action that also edits file before it runs the
// command; confirm prompts name both.
func CLIEditing(command, file string) domain.Capability {
	c := CLI(command)
	c.File = file
	return c
}

// File returns a supported capability carried out by editing a file
// directly; path names the file (or directory) changed, for confirm prompts.
func File(path string) domain.Capability {
	return domain.Capability{Supported: true, Via: domain.ViaFile, Command: path}
}

// SkillCaps returns the skill capabilities every tool adapter shares: list
// and view read the files under dir, remove deletes dir/<name>, and update
// runs the shared skills installer (UpdateSharedSkill).
func SkillCaps(dir string) map[domain.Action]domain.Capability {
	return map[domain.Action]domain.Capability{
		domain.ActList:   {Supported: true, Via: domain.ViaFile},
		domain.ActView:   {Supported: true, Via: domain.ViaFile},
		domain.ActRemove: File(filepath.Join(dir, "<name>")),
		domain.ActUpdate: CLI(SharedSkillUpdateCommand),
	}
}
