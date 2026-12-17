import type { ComponentType } from "react";
import type { components } from "@/api/schema";
import type { TableSearch } from "@/components/data-table";
import { MarketplacesTable } from "@/features/marketplaces/marketplaces-table";
import { McpTable } from "@/features/mcp/mcp-table";
import { PluginsTable } from "@/features/plugins/plugins-table";
import { SkillsTable } from "@/features/skills/skills-table";
import type { Tab } from "@/lib/capabilities";

type Tool = components["schemas"]["Tool"];

export type TabViewProps = {
  tool: Tool;
  search: TableSearch;
  onSearchChange: (s: TableSearch) => void;
};

// The single extension point for the tool page: one view per tab, rendered only
// when the tool is detected and supports listing that tab.
export const tabViews: Record<Tab, ComponentType<TabViewProps>> = {
  marketplaces: MarketplacesTable,
  plugins: PluginsTable,
  skills: SkillsTable,
  mcp: McpTable,
};
