import {
  columnClass,
  type DataTableColumn,
  LongText,
} from "@/components/data-table";
import { actionsColumn, type RowAction } from "@/components/row-actions";
import { Badge } from "@/components/ui/badge";
import { Switch } from "@/components/ui/switch";
import type { McpServer } from "./mcp-schema";

export function targetOf(s: McpServer): string {
  return s.transport === "stdio"
    ? [s.command, ...(s.args ?? [])].filter(Boolean).join(" ")
    : (s.url ?? "");
}

// Column ids are letters only: they travel in the URL's sort param.
export function mcpColumns({
  canToggle,
  onToggle,
  actionsFor,
}: {
  canToggle: boolean;
  onToggle: (s: McpServer, enable: boolean) => void;
  actionsFor: (s: McpServer) => RowAction[];
}): DataTableColumn<McpServer>[] {
  return [
    {
      accessorKey: "name",
      header: "Name",
      meta: { className: `${columnClass.name} font-medium` },
    },
    {
      accessorKey: "transport",
      header: "Transport",
      meta: { className: columnClass.wideOnly },
      cell: ({ row }) => (
        <Badge variant="secondary">{row.original.transport}</Badge>
      ),
    },
    {
      id: "target",
      header: "Command / URL",
      meta: { className: `${columnClass.wrap} ${columnClass.wideOnly}` },
      accessorFn: targetOf,
      cell: ({ row }) => (
        <span className="font-mono text-xs text-muted-foreground">
          <LongText>{targetOf(row.original)}</LongText>
        </span>
      ),
    },
    {
      id: "enabled",
      header: "Enabled",
      accessorFn: (s) =>
        s.enabled === undefined ? "" : s.enabled ? "yes" : "no",
      cell: ({ row }) => {
        const s = row.original;
        if (s.enabled === undefined) return "—";
        if (!canToggle) return s.enabled ? "Yes" : "No";
        // Controlled by server state: it flips only once the list refetches
        // after the confirmed operation succeeded.
        return (
          <Switch
            className="align-middle"
            checked={s.enabled}
            aria-label={`${s.enabled ? "Disable" : "Enable"} ${s.name}`}
            onCheckedChange={(next) => onToggle(s, next)}
          />
        );
      },
    },
    actionsColumn((r) => r.name, actionsFor),
  ];
}
