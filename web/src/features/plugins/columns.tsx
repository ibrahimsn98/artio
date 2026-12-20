import type { components } from "@/api/schema";
import { columnClass, type DataTableColumn } from "@/components/data-table";
import { Revision } from "@/components/revision";
import { actionsColumn, type RowAction } from "@/components/row-actions";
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
    {
      accessorKey: "name",
      header: "Name",
      meta: { className: columnClass.wrap },
    },
    {
      accessorKey: "marketplace",
      header: "Marketplace",
      meta: { className: columnClass.wideOnly },
    },
    {
      accessorKey: "version",
      header: "Version",
      meta: { className: columnClass.wideOnly },
      cell: ({ row }) => <Revision value={row.original.version} />,
    },
    {
      id: "enabled",
      header: "Enabled",
      accessorFn: (p) =>
        p.enabled === undefined ? "" : p.enabled ? "yes" : "no",
      cell: ({ row }) => {
        const p = row.original;
        // A remote plugin is only shown: the tool's online account has it.
        if (p.enabled === undefined || !canToggle || p.remote) {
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
      meta: { className: columnClass.wideOnly },
      accessorFn: (p) => (updateFor(p) ? "yes" : "no"),
      cell: ({ row }) => {
        const u = updateFor(row.original);
        return u ? (
          <Badge variant="secondary">
            <Revision value={u.current} />
            {" → "}
            <Revision value={u.latest} />
          </Badge>
        ) : null;
      },
    },
    actionsColumn((r) => r.name, actionsFor),
  ];
}
