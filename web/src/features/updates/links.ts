import type { components } from "@/api/schema";
import { TOOL_NAMES } from "@/lib/tool-names";
import type { UpdatesSearch } from "./updates-table";

type ToolId = components["schemas"]["ToolId"];

// Searches for links to the Updates page.

export function updatesOf(tool: ToolId): UpdatesSearch {
  return { f: { tool: TOOL_NAMES[tool] } };
}

// Why a check is not complete, for one tool or all. By state: what failed or
// is unknown comes before what is current.
export function uncheckedOf(tool?: ToolId): UpdatesSearch {
  return { all: true, sort: "state:asc", ...(tool ? updatesOf(tool) : {}) };
}
