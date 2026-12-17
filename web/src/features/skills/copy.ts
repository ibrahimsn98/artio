// A shared-installer skill lives once in ~/.agents/skills and every tool
// links it, so an update changes it for all of them. The CLI's prompt says
// the same.
export const SHARED_SKILL_WARNING =
  "Shared skill: updating it affects every tool that links it.";
