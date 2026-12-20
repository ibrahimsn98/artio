import type { components } from "@/api/schema";
import { columnClass, type DataTableColumn } from "@/components/data-table";
import { Revision } from "@/components/revision";
import { actionsColumn, type RowAction } from "@/components/row-actions";
import { StatusBadge } from "@/components/status-badge";
import { Switch } from "@/components/ui/switch";

export type Plugin = components["schemas"]["Plugin"];
export type UpdateStatus = components["schemas"]["UpdateStatus"];

// Column ids are letters only: they travel in the URL's sort param.
export function pluginColumns({
  descriptionFor,
  canToggle,
  onToggle,
  updateFor,
  actionsFor,
}: {
  descriptionFor: (p: Plugin) => string | undefined;
  canToggle: boolean;
  onToggle: (p: Plugin, enable: boolean) => void;
  updateFor: (p: Plugin) => UpdateStatus | undefined;
  actionsFor: (p: Plugin) => RowAction[];
}): DataTableColumn<Plugin>[] {
  return [
    {
      id: "name",
      header: "Name",
      meta: { className: columnClass.wrap },
      // With the description, so the filter finds what people read. The name
      // comes first and has no spaces, so it alone decides the order.
      accessorFn: (p) => `${p.name} ${descriptionFor(p) ?? ""}`,
      cell: ({ row }) => {
        const description = descriptionFor(row.original);
        return (
          <>
            <span className="font-medium">{row.original.name}</span>
            {description ? (
              <span className="line-clamp-1 max-w-md text-muted-foreground">
                {description}
              </span>
            ) : null}
          </>
        );
      },
    },
    {
      accessorKey: "marketplace",
      header: "Marketplace",
      meta: { className: columnClass.widestOnly },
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
            className="align-middle"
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
          <StatusBadge state="available">
            <Revision value={u.current} />
            {" → "}
            <Revision value={u.latest} />
          </StatusBadge>
        ) : null;
      },
    },
    actionsColumn((r) => r.name, actionsFor),
  ];
}
