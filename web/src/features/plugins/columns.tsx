import type { components } from "@/api/schema";
import { columnClass, type DataTableColumn } from "@/components/data-table";
import { NameButton } from "@/components/name-button";
import { Revision } from "@/components/revision";
import { actionsColumn, type RowAction } from "@/components/row-actions";
import { StatusBadge } from "@/components/status-badge";
import { Switch } from "@/components/ui/switch";
import { shortRevision } from "@/lib/revision";

export type Plugin = components["schemas"]["Plugin"];
export type UpdateStatus = components["schemas"]["UpdateStatus"];

// Column ids are letters only: they travel in the URL's sort param.
// The update that a check found for a plugin, as "1.0.0 → 1.1.0".
export function VersionBadge({ update }: { update: UpdateStatus }) {
  return (
    <StatusBadge state="available">
      <Revision value={update.current} />
      {" → "}
      <Revision value={update.latest} />
    </StatusBadge>
  );
}

export function pluginColumns({
  onOpen,
  descriptionFor,
  canToggle,
  onToggle,
  updateFor,
  onUpdate,
  actionsFor,
}: {
  onOpen: (p: Plugin) => void;
  descriptionFor: (p: Plugin) => string | undefined;
  canToggle: boolean;
  onToggle: (p: Plugin, enable: boolean) => void;
  updateFor: (p: Plugin) => UpdateStatus | undefined;
  // Undefined for a plugin that cannot be updated from here.
  onUpdate: (p: Plugin) => (() => void) | undefined;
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
            <NameButton
              name={row.original.name}
              onClick={() => onOpen(row.original)}
            />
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
        if (!u) return null;
        const badge = <VersionBadge update={u} />;
        const update = onUpdate(row.original);
        if (!update) return badge;
        return (
          <button
            type="button"
            onClick={update}
            aria-label={`Update ${row.original.name}: ${shortRevision(u.current)} → ${shortRevision(u.latest)}`}
            className="flex cursor-pointer rounded-full py-0.5 outline-none hover:opacity-75 focus-visible:ring-3 focus-visible:ring-ring/50"
          >
            {badge}
          </button>
        );
      },
    },
    actionsColumn((r) => r.name, actionsFor),
  ];
}
