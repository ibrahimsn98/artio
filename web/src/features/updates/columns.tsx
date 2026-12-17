import type { components } from "@/api/schema";
import type { DataTableColumn } from "@/components/data-table";
import { actionsColumn, type RowAction } from "@/components/row-actions";
import { Badge } from "@/components/ui/badge";

export type UpdateStatus = components["schemas"]["UpdateStatus"];

// The state, and under it why an item is unknown or failed, as text anyone
// can read (a tooltip on a badge is out of keyboard reach).
function StateCell({ item }: { item: UpdateStatus }) {
  return (
    <div className="space-y-1">
      <Badge variant={item.state === "available" ? "default" : "outline"}>
        {item.state}
      </Badge>
      {item.error ? (
        <p className="max-w-xs whitespace-normal break-words text-xs text-muted-foreground">
          {item.error}
        </p>
      ) : null}
    </div>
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
      cell: ({ row }) => <StateCell item={row.original} />,
    },
    actionsColumn((u) => u.ref, actionsFor),
  ];
}
