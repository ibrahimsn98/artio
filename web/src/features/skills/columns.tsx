import type { components } from "@/api/schema";
import type { DataTableColumn } from "@/components/data-table";
import { actionsColumn, type RowAction } from "@/components/row-actions";
import { Badge } from "@/components/ui/badge";

export type Skill = components["schemas"]["Skill"];
type Origin = Skill["origin"];

const ORIGIN_VARIANT: Record<
  Origin,
  "default" | "secondary" | "outline" | "ghost"
> = {
  user: "default",
  plugin: "secondary",
  shared: "outline",
  system: "ghost",
};

export function OriginBadge({ origin }: { origin: Origin }) {
  return <Badge variant={ORIGIN_VARIANT[origin]}>{origin}</Badge>;
}

export function skillColumns(
  actionsFor: (s: Skill) => RowAction[],
): DataTableColumn<Skill>[] {
  return [
    { accessorKey: "name", header: "Name" },
    { accessorKey: "description", header: "Description" },
    {
      accessorKey: "origin",
      header: "Origin",
      cell: ({ row }) => <OriginBadge origin={row.original.origin} />,
    },
    { accessorKey: "scope", header: "Scope" },
    actionsColumn((r) => r.name, actionsFor),
  ];
}
