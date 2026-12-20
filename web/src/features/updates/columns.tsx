import type { components } from "@/api/schema";
import { columnClass, type DataTableColumn } from "@/components/data-table";
import { Revision } from "@/components/revision";
import { StatusBadge, UPDATE_STATES } from "@/components/status-badge";
import { Button } from "@/components/ui/button";
import { TOOL_NAMES } from "@/lib/tool-names";

export type UpdateStatus = components["schemas"]["UpdateStatus"];

// The state, and under it why an item is unknown or failed, as text anyone
// can read (a tooltip on a badge is out of keyboard reach).
function StateCell({ item }: { item: UpdateStatus }) {
  return (
    <div className="space-y-1">
      <StatusBadge state={item.state} />
      {item.error ? (
        <p className="max-w-xs whitespace-normal wrap-anywhere text-xs text-muted-foreground">
          {item.error}
        </p>
      ) : null}
    </div>
  );
}

export function updateColumns({
  withState,
  onUpdate,
}: {
  // Off when every row is an available update.
  withState: boolean;
  // Undefined for an item that cannot be updated.
  onUpdate: (u: UpdateStatus) => (() => void) | undefined;
}): DataTableColumn<UpdateStatus>[] {
  const state: DataTableColumn<UpdateStatus> = {
    id: "state",
    header: "State",
    // As shown, so the filter finds what people read. Sorted, what failed or
    // is unknown comes first.
    accessorFn: (u) => UPDATE_STATES[u.state].label,
    cell: ({ row }) => <StateCell item={row.original} />,
  };
  return [
    // By id: a disabled tool has no GET /tools row, its cached items do.
    {
      id: "tool",
      header: "Tool",
      accessorFn: (u) => TOOL_NAMES[u.tool],
      meta: { className: columnClass.wideOnly },
    },
    {
      accessorKey: "kind",
      header: "Kind",
      meta: { className: columnClass.widestOnly },
    },
    {
      accessorKey: "ref",
      header: "Ref",
      meta: { className: columnClass.wrap },
      cell: ({ row }) => (
        <span className="font-medium">
          {row.original.ref}
          {/* Stands in for the columns a narrow table leaves out. */}
          <span className="block font-normal text-muted-foreground @2xl/table:hidden">
            {`${TOOL_NAMES[row.original.tool]} · ${row.original.kind}`}
          </span>
        </span>
      ),
    },
    {
      accessorKey: "current",
      header: "Current",
      meta: { className: columnClass.wideOnly },
      cell: ({ row }) => <Revision value={row.original.current} />,
    },
    {
      accessorKey: "latest",
      header: "Latest",
      meta: { className: columnClass.wideOnly },
      cell: ({ row }) => <Revision value={row.original.latest} />,
    },
    ...(withState ? [state] : []),
    {
      id: "actions",
      header: () => <span className="sr-only">Actions</span>,
      enableSorting: false,
      enableGlobalFilter: false,
      meta: { className: "text-right" },
      cell: ({ row }) => {
        const { ref, tool } = row.original;
        const update = onUpdate(row.original);
        return update ? (
          <Button
            variant="outline"
            size="sm"
            onClick={update}
            // Several tools can have an item of the same name.
            aria-label={`Update ${ref} for ${TOOL_NAMES[tool]}`}
          >
            Update
          </Button>
        ) : null;
      },
    },
  ];
}
