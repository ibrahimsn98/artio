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

// Whether the tool can add (or, with action "edit", move) a marketplace to a
// branch, tag or commit: only then does that command have a place for one.
export function takesRef(tool: Tool, action: Action = "add"): boolean {
  return (
    find(tool, "marketplaces", action)?.command?.includes("<ref>") ?? false
  );
}

// Fills a capability's display template from one argument, like Go's
// fillPlaceholders: <id>, <name> and <source> take the argument, and
// <marketplace> takes what follows its last "@" (the whole argument if none).
// opts.name fills <name> instead, for a template that also has <source>.
// An optional ref group, Codex's " [--ref=<ref>]" or Claude Code's suffix
// "[#<ref>]", is kept filled, with the whitespace before it (none for a
// suffix), when a ref is given, and removed with that whitespace when not.
// Go's fillRef follows the same rule.
//
// Values go in literally and in one pass: replacer functions, so "$&" or
// "$'" in an argument is not a replacement pattern, and a value is never
// scanned again for placeholders.
export function commandFor(
  tool: Tool,
  tab: Tab,
  action: Action,
  arg: string,
  opts: { ref?: string; name?: string } = {},
): string | undefined {
  const cap = find(tool, tab, action);
  if (!cap?.supported || !cap.command) return undefined;
  const at = arg.lastIndexOf("@");
  const values: Record<string, string> = {
    id: arg,
    name: opts.name ?? arg,
    source: arg,
    marketplace: at >= 0 ? arg.slice(at + 1) : arg,
    ref: opts.ref ?? "",
  };
  // The group is template text, so dropping or keeping it fills nothing yet.
  const template = cap.command.replace(
    /(\s*)\[([^[\]]*<ref>[^[\]]*)\]/g,
    (_, space: string, inner: string) => (opts.ref ? space + inner : ""),
  );
  return template.replace(
    /<(id|name|source|marketplace|ref)>/g,
    (_, key: string) => values[key] ?? "",
  );
}

// Plugins is the preferred landing tab; otherwise the first listable one.
export function landingTab(tool: Tool): Tab {
  if (supports(tool, "plugins", "list")) return "plugins";
  return TABS.find((t) => supports(tool, t, "list")) ?? "plugins";
}

// What an action will touch, for confirm dialogs: a CLI command to run, a
// file to edit when the capability is file-backed, or both when the command
// runs after an edit of the capability's file.
export function targetFor(
  tool: Tool,
  tab: Tab,
  action: Action,
  arg: string,
  opts: { ref?: string; name?: string } = {},
): { command?: string; file?: string } {
  const text = commandFor(tool, tab, action, arg, opts);
  if (!text) return {};
  const cap = find(tool, tab, action);
  if (cap?.via === "file") return { file: text };
  return cap?.file ? { command: text, file: cap.file } : { command: text };
}
