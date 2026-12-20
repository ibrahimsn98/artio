import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useState } from "react";
import { expect, it, vi } from "vitest";
import {
  DataTable,
  type DataTableColumn,
  type TableSearch,
  tableSearchSchema,
} from "@/components/data-table";

type Row = { name: string; kind: string };
const columns: DataTableColumn<Row>[] = [
  { accessorKey: "name", header: "Name" },
  { accessorKey: "kind", header: "Kind" },
];
const data: Row[] = [
  { name: "alpha", kind: "a" },
  { name: "beta", kind: "b" },
  { name: "gamma", kind: "a" },
];
const facets = [
  {
    columnId: "kind",
    title: "Kind",
    options: [
      { label: "A", value: "a" },
      { label: "B", value: "b" },
    ],
  },
];

function Harness({
  initial = {},
  onChange,
}: {
  initial?: TableSearch;
  onChange?: (s: TableSearch) => void;
}) {
  const [search, setSearch] = useState<TableSearch>(initial);
  return (
    <DataTable
      columns={columns}
      data={data}
      isLoading={false}
      search={search}
      onSearchChange={(s) => {
        onChange?.(s);
        setSearch(s);
      }}
      globalFilterPlaceholder="Filter..."
      facets={facets}
    />
  );
}

it("data table filters by q and sorts by column", async () => {
  const onChange = vi.fn();
  render(<Harness initial={{ sort: "name:asc" }} onChange={onChange} />);
  expect(screen.getAllByRole("row")).toHaveLength(4); // header + 3
  await userEvent.type(screen.getByPlaceholderText("Filter..."), "bet");
  expect(onChange).toHaveBeenLastCalledWith({ sort: "name:asc", q: "bet" });
  expect(screen.getAllByRole("row")).toHaveLength(2);
  await userEvent.click(screen.getByRole("button", { name: /Name/ }));
  expect(onChange).toHaveBeenLastCalledWith({ sort: "name:desc", q: "bet" });
});

it("sorts rows in the requested order", () => {
  render(<Harness initial={{ sort: "name:desc" }} />);
  const rows = screen.getAllByRole("row").slice(1);
  expect(within(rows[0] as HTMLElement).getByText("gamma")).toBeTruthy();
});

it("applies facet filters and ignores unknown facet values", () => {
  const { unmount } = render(<Harness initial={{ f: { kind: "b" } }} />);
  expect(screen.getAllByRole("row")).toHaveLength(2);
  unmount();
  render(<Harness initial={{ f: { kind: "removed", nope: "x" } }} />);
  expect(screen.getAllByRole("row")).toHaveLength(4);
});

it("shows skeleton rows while loading", () => {
  render(
    <DataTable
      columns={columns}
      data={[]}
      isLoading
      search={{}}
      onSearchChange={() => {}}
      globalFilterPlaceholder="Filter..."
    />,
  );
  expect(
    document.querySelectorAll('[data-slot="skeleton"]').length,
  ).toBeGreaterThan(0);
});

it("ignores invalid search params", () => {
  expect(tableSearchSchema.parse({ sort: "bad", q: 1 })).toEqual({});
});

it("shows the empty message only when there is no data, not when a filter hides it", () => {
  const table = (rows: Row[], search: TableSearch) => (
    <DataTable
      columns={columns}
      data={rows}
      isLoading={false}
      search={search}
      onSearchChange={() => {}}
      globalFilterPlaceholder="Filter..."
      emptyMessage="All good."
    />
  );
  const { rerender } = render(table([], {}));
  expect(screen.getByText("All good.")).toBeTruthy();
  rerender(table(data, { q: "zzz" }));
  expect(screen.getByText("No results.")).toBeTruthy();
  expect(screen.queryByText("All good.")).toBeNull();
});

it("puts a column's class on its header, cells and placeholders", () => {
  const styled: DataTableColumn<Row>[] = [
    { accessorKey: "name", header: "Name" },
    { accessorKey: "kind", header: "Kind", meta: { className: "wide-only" } },
  ];
  const table = (isLoading: boolean) => (
    <DataTable
      columns={styled}
      data={isLoading ? [] : data}
      isLoading={isLoading}
      search={{}}
      onSearchChange={() => {}}
      globalFilterPlaceholder="Filter..."
    />
  );
  const classed = () =>
    screen
      .getAllByRole("row")
      .map((row) =>
        Array.from(row.children, (c) => c.classList.contains("wide-only")),
      );
  const { rerender } = render(table(false));
  expect(classed()).toEqual(Array(4).fill([false, true])); // header + 3
  rerender(table(true));
  expect(classed()).toEqual(Array(6).fill([false, true])); // header + 5
});

it("ignores a sort by a column that does not exist", () => {
  const onError = vi.spyOn(console, "error").mockImplementation(() => {});
  render(<Harness initial={{ sort: "scope:desc" }} />);
  const names = screen
    .getAllByRole("row")
    .slice(1)
    .map((row) => row.firstElementChild?.textContent);
  expect(names).toEqual(["alpha", "beta", "gamma"]);
  expect(onError).not.toHaveBeenCalled();
  onError.mockRestore();
});
