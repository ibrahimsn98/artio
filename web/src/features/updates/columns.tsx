import type { components } from "@/api/schema";
import type { DataTableColumn } from "@/components/data-table";
import { actionsColumn, type RowAction } from "@/components/row-actions";
import { Badge } from "@/components/ui/badge";
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@/components/ui/tooltip";

export type UpdateStatus = components["schemas"]["UpdateStatus"];

function StateBadge({ item }: { item: UpdateStatus }) {
  const badge = (
    <Badge variant={item.state === "available" ? "default" : "outline"}>
      {item.state}
    </Badge>
  );
  if (!item.error) return badge;
  return (
    <Tooltip>
      <TooltipTrigger asChild>{badge}</TooltipTrigger>
      <TooltipContent>{item.error}</TooltipContent>
    </Tooltip>
  );
}

export function updateColumns(
  toolName: (id: string) => string,
  actionsFor: (u: UpdateStatus) => RowAction[],
): DataTableColumn<UpdateStatus>[] {
  return [
    { id: "tool", header: "Tool", accessorFn: (u) => toolName(u.tool) },
    { accessorKey: "kind", header: "Kind" },
    { accessorKey: "ref", header: "Ref" },
    { accessorKey: "current", header: "Current" },
    { accessorKey: "latest", header: "Latest" },
    {
      id: "state",
      header: "State",
      accessorFn: (u) => u.state,
      cell: ({ row }) => <StateBadge item={row.original} />,
    },
    actionsColumn((u) => u.ref, actionsFor),
  ];
}
