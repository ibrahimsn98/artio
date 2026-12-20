import {
  type Cell,
  type ColumnDef,
  type ColumnFiltersState,
  columnFilteringFeature,
  createFilteredRowModel,
  createSortedRowModel,
  filterFn_equalsString,
  filterFn_includesString,
  globalFilteringFeature,
  type RowData,
  rowSortingFeature,
  type SortingState,
  sortFn_alphanumeric,
  sortFn_basic,
  sortFn_datetime,
  sortFn_text,
  tableFeatures,
  useTable,
} from "@tanstack/react-table";
import {
  ArrowDownIcon,
  ArrowUpIcon,
  ChevronDownIcon,
  ChevronsUpDownIcon,
  SearchIcon,
  XIcon,
} from "lucide-react";
import { type ReactNode, useRef } from "react";
import { z } from "zod";
import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { Input } from "@/components/ui/input";
import { Skeleton } from "@/components/ui/skeleton";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { count } from "@/lib/plural";
import { cn } from "@/lib/utils";

export const tableSearchSchema = z.object({
  q: z.string().optional().catch(undefined),
  sort: z
    .string()
    .regex(/^[a-zA-Z]+:(asc|desc)$/)
    .optional()
    .catch(undefined),
  f: z.record(z.string(), z.string()).optional().catch(undefined),
});
export type TableSearch = z.infer<typeof tableSearchSchema>;

// className goes on the column's header, its cells and their placeholders.
type ColumnMeta = { className?: string };

const features = tableFeatures({
  columnMeta: {} as ColumnMeta,
  columnFilteringFeature,
  globalFilteringFeature,
  rowSortingFeature,
  filteredRowModel: createFilteredRowModel(),
  sortedRowModel: createSortedRowModel(),
  filterFns: {
    equalsString: filterFn_equalsString,
    includesString: filterFn_includesString,
  },
  sortFns: {
    alphanumeric: sortFn_alphanumeric,
    basic: sortFn_basic,
    datetime: sortFn_datetime,
    text: sortFn_text,
  },
});

export type DataTableColumn<T extends RowData> = ColumnDef<typeof features, T>;

// Column classes that fit a table to the width it gets. They follow the table's
// own container, not the window: next to the open sidebar a 768px window leaves
// a table 464px.
//
// Cells stay on one line by default, so one long value widens the whole table.
// A column whose values can be long needs a class that wraps, and LongText to
// keep its rows short.
export const columnClass = {
  // Secondary: left out of a narrow table.
  wideOnly: "hidden @2xl/table:table-cell",
  // The first to go, where the other columns need the room more.
  widestOnly: "hidden @4xl/table:table-cell",
  // Text of unknown length. It wraps only once the table has no room left.
  wrap: "whitespace-normal wrap-anywhere",
  // A name next to a longer wrapping column, which would squeeze it.
  name: "whitespace-normal wrap-anywhere @2xl/table:min-w-40",
};

// Text of unknown length in a cell, cut after two lines. The clamp cannot go on
// the cell itself: it would no longer lay out as one.
export function LongText({ children }: { children: string }) {
  return <span className="line-clamp-2">{children}</span>;
}

export type Facet = {
  columnId: string;
  title: string;
  options: { label: string; value: string }[];
};

// Calls the column's cell function, unlike the library's FlexRender, which makes
// a component of it. Pages make their columns anew on each render, so React
// would see new components and replace every cell, losing the focus in it.
// A cell function cannot use hooks for this reason; a component in it can.
function renderCell<T extends RowData>(
  cell: Cell<typeof features, T>,
): ReactNode {
  const content = cell.column.columnDef.cell;
  return typeof content === "function" ? content(cell.getContext()) : content;
}

const ALL = "__all__";
const CELL_PADDING = "px-2.5 @2xl/table:px-3.5";
const SKELETON_ROWS = 5;

function parseSort(sort: string | undefined): SortingState {
  if (!sort) return [];
  const [id, dir] = sort.split(":");
  return id ? [{ id, desc: dir === "desc" }] : [];
}

export function DataTable<T extends RowData>({
  columns,
  data,
  isLoading,
  search,
  onSearchChange,
  noun,
  toolbar,
  facets,
  emptyMessage,
}: {
  columns: DataTableColumn<T>[];
  data: T[];
  isLoading: boolean;
  search: TableSearch;
  onSearchChange: (s: TableSearch) => void;
  // What one row is, such as "plugin". Names the filter and the row count.
  noun: string;
  toolbar?: ReactNode;
  facets?: Facet[];
  // Shown when there is no data at all; a filter that hides every row still
  // says there are no results.
  emptyMessage?: ReactNode;
}) {
  // Stale deep links: a facet value that matches no option is ignored.
  const activeFacets: Record<string, string> = {};
  for (const facet of facets ?? []) {
    const value = search.f?.[facet.columnId];
    if (value && facet.options.some((o) => o.value === value)) {
      activeFacets[facet.columnId] = value;
    }
  }
  const columnFilters: ColumnFiltersState = Object.entries(activeFacets).map(
    ([id, value]) => ({ id, value }),
  );
  const sorting = parseSort(search.sort);

  const table = useTable({
    features,
    columns,
    data,
    defaultColumn: { filterFn: "equalsString" },
    globalFilterFn: "includesString",
    getColumnCanGlobalFilter: () => true,
    state: { sorting, columnFilters, globalFilter: search.q ?? "" },
  });

  const update = (patch: Partial<TableSearch>) => {
    const next = { ...search, ...patch };
    // Keep URLs tidy: drop empty values.
    if (!next.q) delete next.q;
    if (!next.sort) delete next.sort;
    if (!next.f || Object.keys(next.f).length === 0) delete next.f;
    onSearchChange(next);
  };

  const toggleSort = (id: string) => {
    const current = sorting[0];
    if (current?.id !== id) return update({ sort: `${id}:asc` });
    update({ sort: current.desc ? undefined : `${id}:desc` });
  };

  const setFacet = (columnId: string, value: string) => {
    const f = { ...search.f };
    if (value === ALL) delete f[columnId];
    else f[columnId] = value;
    update({ f });
  };

  const empty = !isLoading && data.length === 0;
  const filtered = !empty && (Boolean(search.q) || columnFilters.length > 0);
  const filterInput = useRef<HTMLInputElement>(null);
  const clearFilters = (
    <Button
      variant="ghost"
      size="sm"
      onClick={() => {
        update({ q: undefined, f: undefined });
        // This button goes away: keep the keyboard's place.
        filterInput.current?.focus();
      }}
    >
      <XIcon aria-hidden="true" />
      Clear filters
    </Button>
  );

  const headerGroups = table.getHeaderGroups();
  const rows = table.getRowModel().rows;
  const leafColumns = table.getAllLeafColumns();

  return (
    <div className="@container/table min-w-0 space-y-4">
      {empty && !toolbar ? null : (
        <div className="flex flex-wrap items-center gap-2">
          {empty ? null : (
            <>
              <div className="relative w-full max-w-xs">
                <SearchIcon
                  aria-hidden="true"
                  className="pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-muted-foreground"
                />
                <Input
                  ref={filterInput}
                  className="pl-8.5"
                  placeholder={`Filter ${noun}s`}
                  aria-label={`Filter ${noun}s`}
                  value={search.q ?? ""}
                  onChange={(e) => update({ q: e.target.value })}
                />
              </div>
              {facets?.map((facet) => {
                const active = activeFacets[facet.columnId];
                const label = facet.options.find(
                  (o) => o.value === active,
                )?.label;
                return (
                  <DropdownMenu key={facet.columnId}>
                    <DropdownMenuTrigger asChild>
                      <Button
                        variant="outline"
                        className={cn(
                          label &&
                            "border-transparent bg-primary-soft text-link hover:bg-primary-soft hover:text-link dark:bg-primary-soft dark:hover:bg-primary-soft",
                        )}
                      >
                        {label ? `${facet.title}: ${label}` : facet.title}
                        <ChevronDownIcon aria-hidden="true" />
                      </Button>
                    </DropdownMenuTrigger>
                    <DropdownMenuContent align="start">
                      <DropdownMenuRadioGroup
                        value={active ?? ALL}
                        onValueChange={(v) => setFacet(facet.columnId, v)}
                      >
                        <DropdownMenuRadioItem value={ALL}>
                          All
                        </DropdownMenuRadioItem>
                        {facet.options.map((o) => (
                          <DropdownMenuRadioItem key={o.value} value={o.value}>
                            {o.label}
                          </DropdownMenuRadioItem>
                        ))}
                      </DropdownMenuRadioGroup>
                    </DropdownMenuContent>
                  </DropdownMenu>
                );
              })}
            </>
          )}
          {filtered ? clearFilters : null}
          {toolbar ? <div className="ml-auto flex gap-2">{toolbar}</div> : null}
        </div>
      )}
      <div className="overflow-x-auto rounded-xl border bg-card">
        <Table>
          <TableHeader>
            {headerGroups.map((group) => (
              <TableRow key={group.id}>
                {group.headers.map((header) => {
                  const sortable = header.column.getCanSort();
                  const dir = sorting.find((s) => s.id === header.column.id);
                  const SortIcon = dir
                    ? dir.desc
                      ? ArrowDownIcon
                      : ArrowUpIcon
                    : ChevronsUpDownIcon;
                  return (
                    <TableHead
                      key={header.id}
                      className={cn(
                        CELL_PADDING,
                        "text-muted-foreground",
                        header.column.columnDef.meta?.className,
                      )}
                    >
                      {header.isPlaceholder ? null : sortable ? (
                        <Button
                          variant="ghost"
                          size="sm"
                          // Cancels its own padding and border: the label
                          // starts where the cells' text does.
                          className="-ml-2.75"
                          onClick={() => toggleSort(header.column.id)}
                        >
                          <table.FlexRender header={header} />
                          <SortIcon
                            aria-hidden="true"
                            className={dir ? "text-link" : "opacity-50"}
                          />
                        </Button>
                      ) : (
                        <table.FlexRender header={header} />
                      )}
                    </TableHead>
                  );
                })}
              </TableRow>
            ))}
          </TableHeader>
          <TableBody>
            {isLoading ? (
              Array.from({ length: SKELETON_ROWS }, (_, i) => (
                // biome-ignore lint/suspicious/noArrayIndexKey: static placeholders
                <TableRow key={i}>
                  {leafColumns.map((column) => (
                    <TableCell
                      key={column.id}
                      className={cn(
                        CELL_PADDING,
                        column.columnDef.meta?.className,
                      )}
                    >
                      <Skeleton className="h-4 w-full" />
                    </TableCell>
                  ))}
                </TableRow>
              ))
            ) : rows.length === 0 ? (
              <TableRow>
                <TableCell
                  colSpan={leafColumns.length}
                  className="h-24 text-center text-muted-foreground"
                >
                  {(empty && emptyMessage) || (
                    <div className="space-y-2">
                      <p>No results.</p>
                      {filtered ? clearFilters : null}
                    </div>
                  )}
                </TableCell>
              </TableRow>
            ) : (
              rows.map((row) => (
                <TableRow key={row.id}>
                  {row.getAllCells().map((cell) => (
                    <TableCell
                      key={cell.id}
                      className={cn(
                        CELL_PADDING,
                        cell.column.columnDef.meta?.className,
                      )}
                    >
                      {renderCell(cell)}
                    </TableCell>
                  ))}
                </TableRow>
              ))
            )}
          </TableBody>
        </Table>
      </div>
      <p role="status" className="text-sm text-muted-foreground">
        {isLoading || empty
          ? ""
          : rows.length === data.length
            ? count(data.length, noun)
            : `${rows.length} of ${count(data.length, noun)}`}
      </p>
    </div>
  );
}
