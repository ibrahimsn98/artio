import type { components } from "@/api/schema";
import {
  columnClass,
  type DataTableColumn,
  LongText,
} from "@/components/data-table";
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
    {
      accessorKey: "name",
      header: "Name",
      meta: { className: columnClass.name },
    },
    {
      accessorKey: "description",
      header: "Description",
      meta: { className: `${columnClass.wrap} ${columnClass.wideOnly}` },
      cell: ({ row }) => <LongText>{row.original.description}</LongText>,
    },
    {
      accessorKey: "origin",
      header: "Origin",
      cell: ({ row }) => <OriginBadge origin={row.original.origin} />,
    },
    actionsColumn((r) => r.name, actionsFor),
  ];
}
