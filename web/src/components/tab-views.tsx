import type { ComponentType } from "react";
import type { components } from "@/api/schema";
import type { TableSearch } from "@/components/data-table";
import { MarketplacesTable } from "@/features/marketplaces/marketplaces-table";
import { PluginsTable } from "@/features/plugins/plugins-table";
import { SkillsTable } from "@/features/skills/skills-table";
import { kindLabel, type Tab } from "@/lib/capabilities";

type Tool = components["schemas"]["Tool"];

export type TabViewProps = {
  tool: Tool;
  search: TableSearch;
  onSearchChange: (s: TableSearch) => void;
};

function ComingSoon({ tab }: { tab: Tab }) {
  return (
    <p className="text-sm text-muted-foreground">
      {`The ${kindLabel(tab)} view is not available yet.`}
    </p>
  );
}

// The single extension point for the tool page: one view per tab, rendered only
// when the tool is detected and supports listing that tab. Later tasks replace
// these entries; they do not add routes.
export const tabViews: Record<Tab, ComponentType<TabViewProps>> = {
  marketplaces: MarketplacesTable,
  plugins: PluginsTable,
  skills: SkillsTable,
  mcp: () => <ComingSoon tab="mcp" />,
};
