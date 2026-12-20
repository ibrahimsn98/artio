import type { components } from "@/api/schema";
import {
  columnClass,
  type DataTableColumn,
  LongText,
} from "@/components/data-table";
import { NameButton } from "@/components/name-button";
import { actionsColumn, type RowAction } from "@/components/row-actions";
import { Badge } from "@/components/ui/badge";

export type Skill = components["schemas"]["Skill"];
type Origin = Skill["origin"];

export const ORIGIN_LABELS: Record<Origin, string> = {
  user: "User",
  plugin: "Plugin",
  shared: "Shared",
  system: "System",
};
export const ORIGINS = Object.keys(ORIGIN_LABELS) as Origin[];

// Neutral on purpose: color is for what needs attention.
export function OriginBadge({ origin }: { origin: Origin }) {
  return <Badge variant="secondary">{ORIGIN_LABELS[origin]}</Badge>;
}

export function skillColumns({
  onOpen,
  actionsFor,
}: {
  // Undefined when the tool cannot show a skill.
  onOpen?: (s: Skill) => void;
  actionsFor: (s: Skill) => RowAction[];
}): DataTableColumn<Skill>[] {
  return [
    {
      accessorKey: "name",
      header: "Name",
      meta: { className: `${columnClass.name} font-medium` },
      cell: ({ row }) =>
        onOpen ? (
          <NameButton
            name={row.original.name}
            onClick={() => onOpen(row.original)}
          />
        ) : (
          row.original.name
        ),
    },
    {
      accessorKey: "description",
      header: "Description",
      meta: { className: `${columnClass.wrap} ${columnClass.wideOnly}` },
      cell: ({ row }) => (
        <span className="text-muted-foreground">
          <LongText>{row.original.description}</LongText>
        </span>
      ),
    },
    {
      accessorKey: "origin",
      header: "Origin",
      cell: ({ row }) => <OriginBadge origin={row.original.origin} />,
    },
    actionsColumn((r) => r.name, actionsFor),
  ];
}
