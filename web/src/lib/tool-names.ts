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
