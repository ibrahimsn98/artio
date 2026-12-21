import type { RowData } from "@tanstack/react-table";
import { type LucideIcon, MoreHorizontalIcon } from "lucide-react";
import type { DataTableColumn } from "@/components/data-table";
import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";

export type RowAction = {
  label: string;
  icon: LucideIcon;
  onSelect: () => void;
  destructive?: boolean;
};

// The row's "..." menu. Renders nothing when no action applies.
export function RowActions({
  name,
  actions,
}: {
  name: string;
  actions: RowAction[];
}) {
  if (actions.length === 0) return null;
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button variant="ghost" size="icon" aria-label={`Actions for ${name}`}>
          <MoreHorizontalIcon />
        </Button>
      </DropdownMenuTrigger>
      {/* As wide as its longest item: the trigger is only an icon wide. */}
      <DropdownMenuContent align="end" className="w-auto">
        {actions.map((a) => (
          <DropdownMenuItem
            key={a.label}
            variant={a.destructive ? "destructive" : "default"}
            onSelect={a.onSelect}
          >
            <a.icon aria-hidden="true" />
            {a.label}
          </DropdownMenuItem>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

// The trailing actions column shared by every resource table.
export function actionsColumn<T extends RowData>(
  nameOf: (row: T) => string,
  actionsFor: (row: T) => RowAction[],
): DataTableColumn<T> {
  return {
    id: "actions",
    header: () => <span className="sr-only">Actions</span>,
    enableSorting: false,
    enableGlobalFilter: false,
    cell: ({ row }) => (
      <RowActions
        name={nameOf(row.original)}
        actions={actionsFor(row.original)}
      />
    ),
  };
}
