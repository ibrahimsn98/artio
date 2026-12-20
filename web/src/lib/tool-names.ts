import type { components } from "@/api/schema";

type ToolId = components["schemas"]["ToolId"];

// Every tool artio knows, by id, in registry order. Use it where a tool's
// name is needed without a GET /tools row: that list leaves out the tools
// the settings disable. The Record type keeps it exhaustive, so a new
// ToolId fails the build until it is named here.
export const TOOL_NAMES: Record<ToolId, string> = {
  "claude-code": "Claude Code",
  codex: "Codex",
  omp: "OMP",
  opencode: "OpenCode",
  pi: "Pi",
};

export const TOOL_IDS = Object.keys(TOOL_NAMES) as ToolId[];

// Each tool's mark in the UI: our own letters and color, not the tool's logo.
// The letters are white, so every color has to be dark enough for them.
export const TOOL_TILES: Record<ToolId, { letters: string; color: string }> = {
  "claude-code": { letters: "CC", color: "oklch(0.5 0.17 305)" },
  codex: { letters: "Cx", color: "oklch(0.49 0.12 240)" },
  omp: { letters: "OM", color: "oklch(0.47 0.085 195)" },
  opencode: { letters: "OC", color: "oklch(0.42 0.025 260)" },
  pi: { letters: "Pi", color: "oklch(0.52 0.19 350)" },
};
