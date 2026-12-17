import type { components } from "@/api/schema";
import type { DataTableColumn } from "@/components/data-table";
import { type RowAction, RowActions } from "@/components/row-actions";
import { Badge } from "@/components/ui/badge";
import { Switch } from "@/components/ui/switch";

export type Plugin = components["schemas"]["Plugin"];
export type UpdateStatus = components["schemas"]["UpdateStatus"];

// Column ids are letters only: they travel in the URL's sort param.
export function pluginColumns({
  canToggle,
  onToggle,
  updateFor,
  actionsFor,
}: {
  canToggle: boolean;
  onToggle: (p: Plugin, enable: boolean) => void;
  updateFor: (p: Plugin) => UpdateStatus | undefined;
  actionsFor: (p: Plugin) => RowAction[];
}): DataTableColumn<Plugin>[] {
  return [
    { accessorKey: "name", header: "Name" },
    { accessorKey: "marketplace", header: "Marketplace" },
    { accessorKey: "version", header: "Version" },
    {
      id: "enabled",
      header: "Enabled",
      accessorFn: (p) =>
        p.enabled === undefined ? "" : p.enabled ? "yes" : "no",
      cell: ({ row }) => {
        const p = row.original;
        if (p.enabled === undefined || !canToggle) {
          return p.enabled === undefined ? "—" : p.enabled ? "Yes" : "No";
        }
        // Controlled by server state: the switch only flips once the list
        // refetches after the confirmed command succeeded.
        return (
          <Switch
            checked={p.enabled}
            aria-label={`${p.enabled ? "Disable" : "Enable"} ${p.name}`}
            onCheckedChange={(next) => onToggle(p, next)}
          />
        );
      },
    },
    {
      id: "updates",
      header: "Update",
      accessorFn: (p) => (updateFor(p) ? "yes" : "no"),
      cell: ({ row }) => {
        const u = updateFor(row.original);
        return u ? (
          <Badge variant="secondary">{`${u.current} → ${u.latest}`}</Badge>
        ) : null;
      },
    },
    { accessorKey: "scope", header: "Scope" },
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
