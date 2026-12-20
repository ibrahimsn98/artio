import type { components } from "@/api/schema";
import type { Tab } from "@/lib/capabilities";
import type { UpdateStatus } from "./columns";
import { updateTab } from "./update-request";

type Tool = components["schemas"]["Tool"];

export type UpdateStep = {
  tool: Tool;
  tab: Tab;
  item: UpdateStatus;
  // The other tools a shared skill changes with it.
  sharedWith: Tool[];
};

// What "Update all" runs, in order, for every tool or only one of them. Only
// known updates: what is unknown or failed its check is left to the user.
export function updateQueue(
  items: UpdateStatus[],
  tools: Tool[],
  only?: Tool["id"],
): UpdateStep[] {
  const detected = new Map(
    tools.filter((t) => t.detected).map((t) => [t.id, t]),
  );
  const toolsOfSkill = (name: string) =>
    items
      .filter((i) => i.kind === "skill" && i.ref === name)
      .flatMap((i) => detected.get(i.tool) ?? []);

  const steps = items.flatMap((item): UpdateStep[] => {
    const tool = detected.get(item.tool);
    const tab = updateTab(tool, item);
    if (!tool || !tab || item.state !== "available") return [];
    if (only && tool.id !== only) return [];
    const sharedWith =
      item.kind === "skill"
        ? toolsOfSkill(item.ref).filter((t) => t.id !== tool.id)
        : [];
    return [{ tool, tab, item, sharedWith }];
  });
  const ofKind = (kind: UpdateStatus["kind"]) =>
    steps.filter((s) => s.item.kind === kind);

  // Updating a plugin refreshes its marketplace first.
  const plugins = ofKind("plugin");
  const refreshed = new Set(
    plugins.map(({ tool, item }) => {
      const marketplace = item.ref.slice(item.ref.lastIndexOf("@") + 1);
      return `${tool.id} ${marketplace}`;
    }),
  );
  const marketplaces = ofKind("marketplace").filter(
    ({ tool, item }) => !refreshed.has(`${tool.id} ${item.ref}`),
  );
  // A shared skill is one copy for all tools: the first one updates it.
  const skills = ofKind("skill").filter(
    (step, i, all) => all.findIndex((s) => s.item.ref === step.item.ref) === i,
  );

  return [...plugins, ...marketplaces, ...skills];
}
