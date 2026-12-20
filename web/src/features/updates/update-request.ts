import { api, unwrap } from "@/api/client";
import type { OpResult } from "@/api/mutations";
import type { components } from "@/api/schema";
import { supports, type Tab } from "@/lib/capabilities";
import type { UpdateStatus } from "./columns";

type Tool = components["schemas"]["Tool"];

// The tab an update kind lives under; MCP servers have no update action.
const TAB_OF: Partial<Record<UpdateStatus["kind"], Tab>> = {
  plugin: "plugins",
  skill: "skills",
  marketplace: "marketplaces",
};

// The tab whose update action updates the item, if the tool has one.
export function updateTab(
  tool: Tool | undefined,
  item: UpdateStatus,
): Tab | undefined {
  const tab = TAB_OF[item.kind];
  return tool && tab && supports(tool, tab, "update") ? tab : undefined;
}

export async function requestUpdate(item: UpdateStatus): Promise<OpResult> {
  const { tool, ref } = item;
  switch (item.kind) {
    case "plugin":
      return unwrap(
        await api.POST("/tools/{tool}/plugins/{id}/update", {
          params: { path: { tool, id: ref } },
        }),
      );
    case "skill":
      return unwrap(
        await api.POST("/tools/{tool}/skills/{name}/update", {
          params: { path: { tool, name: ref } },
        }),
      );
    default:
      return unwrap(
        await api.POST("/tools/{tool}/marketplaces/{name}/update", {
          params: { path: { tool, name: ref } },
        }),
      );
  }
}
