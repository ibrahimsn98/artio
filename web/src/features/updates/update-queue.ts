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
  // The marketplace whose own update comes with this plugin's.
  refreshes?: string;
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

  // Updating a plugin refreshes its marketplace first, so that one needs no
  // step of its own.
  const available = ofKind("marketplace");
  const plugins = ofKind("plugin").map((step) => ({
    ...step,
    refreshes: available.find(
      (m) =>
        m.tool.id === step.tool.id && step.item.ref.endsWith(`@${m.item.ref}`),
    )?.item.ref,
  }));
  const marketplaces = available.filter(
    (m) =>
      !plugins.some(
        (p) => p.tool.id === m.tool.id && p.refreshes === m.item.ref,
      ),
  );
  // A shared skill is one copy for all tools: the first one updates it.
  const skills = ofKind("skill").filter(
    (step, i, all) => all.findIndex((s) => s.item.ref === step.item.ref) === i,
  );

  return [...plugins, ...marketplaces, ...skills];
}
