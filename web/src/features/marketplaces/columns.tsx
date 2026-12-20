import type { components } from "@/api/schema";
import { columnClass, type DataTableColumn } from "@/components/data-table";
import { RelativeTime } from "@/components/relative-time";
import { actionsColumn, type RowAction } from "@/components/row-actions";
import { Badge } from "@/components/ui/badge";

export type Marketplace = components["schemas"]["Marketplace"];

export function marketplaceColumns(
  actionsFor: (m: Marketplace) => RowAction[],
): DataTableColumn<Marketplace>[] {
  return [
    {
      accessorKey: "name",
      header: "Name",
      meta: { className: `${columnClass.name} font-medium` },
    },
    {
      id: "source",
      header: "Source",
      meta: { className: columnClass.wrap },
      accessorFn: (m) => m.source.value,
      cell: ({ row }) => {
        const { type, value, ref } = row.original.source;
        return (
          <span className="flex items-center gap-2">
            <Badge variant="outline">{type}</Badge>
            <span>{value}</span>
            {ref ? <span className="text-muted-foreground">@{ref}</span> : null}
          </span>
        );
      },
    },
    {
      id: "updated",
      header: "Last updated",
      meta: { className: columnClass.wideOnly },
      accessorFn: (m) => m.lastUpdated ?? "",
      cell: ({ row }) =>
        row.original.lastUpdated ? (
          <RelativeTime value={row.original.lastUpdated} />
        ) : (
          "—"
        ),
    },
    {
      id: "auto",
      header: "Auto-update",
      meta: { className: columnClass.wideOnly },
      enableSorting: false,
      accessorFn: (m) => (m.autoUpdate ? "On" : "Off"),
    },
    actionsColumn((r) => r.name, actionsFor),
  ];
}
