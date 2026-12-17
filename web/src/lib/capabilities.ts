import type { components } from "@/api/schema";

type Tool = components["schemas"]["Tool"];
type Action = components["schemas"]["Action"];
type ResourceKind = components["schemas"]["ResourceKind"];

export type Tab = "marketplaces" | "plugins" | "skills" | "mcp";
export type QueryKind = Tab | "catalog";

const resourceKind: Record<Tab, ResourceKind> = {
  marketplaces: "marketplace",
  plugins: "plugin",
  skills: "skill",
  mcp: "mcp",
};

const labels: Record<Tab, string> = {
  marketplaces: "marketplaces",
  plugins: "plugins",
  skills: "skills",
  mcp: "MCP servers",
};

export const TABS: readonly Tab[] = [
  "marketplaces",
  "plugins",
  "skills",
  "mcp",
];

const titles: Record<Tab, string> = {
  marketplaces: "Marketplaces",
  plugins: "Plugins",
  skills: "Skills",
  mcp: "MCP servers",
};

export function tabTitle(tab: Tab): string {
  return titles[tab];
}

export function isTab(v: string): v is Tab {
  return (TABS as readonly string[]).includes(v);
}

export function kindLabel(tab: Tab): string {
  return labels[tab];
}

function find(tool: Tool, tab: Tab, action: Action) {
  const kind = resourceKind[tab];
  return tool.capabilities.find((c) => c.kind === kind && c.action === action);
}

export function supports(tool: Tool, tab: Tab, action: Action): boolean {
  return find(tool, tab, action)?.supported ?? false;
}

export function commandFor(
  tool: Tool,
  tab: Tab,
  action: Action,
  vars: Record<string, string>,
): string | undefined {
  const cap = find(tool, tab, action);
  if (!cap?.supported || !cap.command) return undefined;
  return cap.command.replace(/<([^<>]+)>/g, (m, key: string) =>
    Object.hasOwn(vars, key) ? (vars[key] as string) : m,
  );
}

// Plugins is the preferred landing tab; otherwise the first listable one.
export function landingTab(tool: Tool): Tab {
  if (supports(tool, "plugins", "list")) return "plugins";
  return TABS.find((t) => supports(tool, t, "list")) ?? "plugins";
}

// What an action will touch, for confirm dialogs: a CLI command to run, or a
// file to edit when the capability is file-backed.
export function targetFor(
  tool: Tool,
  tab: Tab,
  action: Action,
  vars: Record<string, string>,
): { command?: string; file?: string } {
  const text = commandFor(tool, tab, action, vars);
  if (!text) return {};
  return find(tool, tab, action)?.via === "file"
    ? { file: text }
    : { command: text };
}
