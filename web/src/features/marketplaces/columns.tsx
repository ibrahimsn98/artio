import type { components } from "@/api/schema";
import type { DataTableColumn } from "@/components/data-table";
import { type RowAction, RowActions } from "@/components/row-actions";
import { Badge } from "@/components/ui/badge";

export type Marketplace = components["schemas"]["Marketplace"];

export function marketplaceColumns(
  actionsFor: (m: Marketplace) => RowAction[],
): DataTableColumn<Marketplace>[] {
  return [
    { accessorKey: "name", header: "Name" },
    {
      id: "source",
      header: "Source",
      accessorFn: (m) => m.source.value,
      cell: ({ row }) => {
        const { type, value, ref } = row.original.source;
        return (
          <span className="flex items-center gap-2">
            <Badge variant="outline">{type}</Badge>
            <span className="break-all">{value}</span>
            {ref ? <span className="text-muted-foreground">@{ref}</span> : null}
          </span>
        );
      },
    },
    {
      id: "updated",
      header: "Last updated",
      accessorFn: (m) => m.lastUpdated ?? "",
      cell: ({ row }) =>
        row.original.lastUpdated
          ? new Date(row.original.lastUpdated).toLocaleString()
          : "—",
    },
    {
      id: "auto",
      header: "Auto-update",
      enableSorting: false,
      accessorFn: (m) => (m.autoUpdate ? "yes" : "no"),
    },
    {
      id: "actions",
      header: () => <span className="sr-only">Actions</span>,
      enableSorting: false,
      enableGlobalFilter: false,
      cell: ({ row }) => (
        <RowActions
          name={row.original.name}
          actions={actionsFor(row.original)}
        />
      ),
    },
  ];
}
