import { useQuery } from "@tanstack/react-query";
import { CircleArrowUpIcon } from "lucide-react";
import { useState } from "react";
import { api, unwrap } from "@/api/client";
import { toolsQuery, updatesQuery } from "@/api/queries";
import type { components } from "@/api/schema";
import {
  DataTable,
  type Facet,
  type TableSearch,
} from "@/components/data-table";
import { ErrorState } from "@/components/error-state";
import { OpConfirm } from "@/components/op-confirm";
import { PageHeader } from "@/components/page-header";
import type { RowAction } from "@/components/row-actions";
import { Button } from "@/components/ui/button";
import { Label } from "@/components/ui/label";
import { Switch } from "@/components/ui/switch";
import { SHARED_SKILL_WARNING } from "@/features/skills/copy";
import { supports, type Tab } from "@/lib/capabilities";
import { TOOL_NAMES } from "@/lib/tool-names";
import { CheckUpdatesButton } from "./check-updates-button";
import { type UpdateStatus, updateColumns } from "./columns";
import { summarize } from "./summary";
import { UpdateAllButton } from "./update-all";

type Tool = components["schemas"]["Tool"];
type UpdateReport = components["schemas"]["UpdateReport"];

export type UpdatesSearch = TableSearch & { all?: boolean };

// The tab an update kind lives under; MCP servers have no update action.
const tabOf: Partial<Record<UpdateStatus["kind"], Tab>> = {
  plugin: "plugins",
  skill: "skills",
  marketplace: "marketplaces",
};

function request(tool: Tool, item: UpdateStatus) {
  const tid = tool.id;
  switch (item.kind) {
    case "plugin":
      return async () =>
        unwrap(
          await api.POST("/tools/{tool}/plugins/{id}/update", {
            params: { path: { tool: tid, id: item.ref } },
          }),
        );
    case "skill":
      return async () =>
        unwrap(
          await api.POST("/tools/{tool}/skills/{name}/update", {
            params: { path: { tool: tid, name: item.ref } },
          }),
        );
    default:
      return async () =>
        unwrap(
          await api.POST("/tools/{tool}/marketplaces/{name}/update", {
            params: { path: { tool: tid, name: item.ref } },
          }),
        );
  }
}

function EmptyUpdates({
  report,
  onDetails,
}: {
  report?: UpdateReport;
  onDetails: () => void;
}) {
  if (!report?.checkedAt) return "Not checked yet.";
  const { text, complete } = summarize(report.items);
  return (
    <>
      {text}
      {complete ? null : (
        <Button variant="link" onClick={onDetails}>
          Show details
        </Button>
      )}
    </>
  );
}

export function UpdatesTable({
  search,
  onSearchChange,
}: {
  search: UpdatesSearch;
  onSearchChange: (s: UpdatesSearch) => void;
}) {
  const updates = useQuery(updatesQuery());
  const tools = useQuery(toolsQuery());
  const [active, setActive] = useState<{
    tool: Tool;
    item: UpdateStatus;
  } | null>(null);

  if (updates.isError)
    return (
      <ErrorState
        error={updates.error}
        onRetry={() => void updates.refetch()}
      />
    );
  if (tools.isError)
    return (
      <ErrorState error={tools.error} onRetry={() => void tools.refetch()} />
    );

  const all = search.all === true;
  const toolOf = (id: string) => tools.data?.find((t) => t.id === id);
  const reported = updates.data?.items ?? [];
  const items = reported.filter((i) => all || i.state === "available");
  const facets: Facet[] = [
    {
      columnId: "tool",
      title: "Tool",
      options: [...new Set(reported.map((i) => TOOL_NAMES[i.tool]))]
        .sort()
        .map((name) => ({ label: name, value: name })),
    },
  ];

  const actionsFor = (item: UpdateStatus): RowAction[] => {
    const tool = toolOf(item.tool);
    const tab = tabOf[item.kind];
    // Offered unless up to date: unknown and error items may still update.
    if (!tool || !tab || item.state === "up-to-date") return [];
    if (!supports(tool, tab, "update")) return [];
    return [
      {
        label: "Update",
        icon: CircleArrowUpIcon,
        onSelect: () => setActive({ tool, item }),
      },
    ];
  };

  const { all: _all, ...table } = search;
  const change = (next: TableSearch) =>
    onSearchChange(all ? { ...next, all } : next);
  const showAll = () => onSearchChange({ ...table, all: true });

  return (
    <div className="space-y-4">
      <PageHeader
        title="Updates"
        actions={
          <div className="flex flex-wrap items-center gap-x-2 gap-y-2">
            <CheckUpdatesButton
              label="Check now"
              checkedAt={updates.data?.checkedAt}
            />
            <UpdateAllButton />
          </div>
        }
      />
      <DataTable
        columns={updateColumns(actionsFor)}
        data={items}
        isLoading={updates.isPending || tools.isPending}
        search={table}
        onSearchChange={change}
        noun={all ? "item" : "update"}
        facets={facets}
        emptyMessage={
          <EmptyUpdates report={updates.data} onDetails={showAll} />
        }
        toolbar={
          <div className="flex items-center gap-2">
            <Switch
              id="updates-all"
              checked={all}
              onCheckedChange={(v) => (v ? showAll() : onSearchChange(table))}
            />
            <Label htmlFor="updates-all">Show all items</Label>
          </div>
        }
      />
      {active ? (
        <OpConfirm
          tool={active.tool}
          tab={tabOf[active.item.kind] ?? "plugins"}
          action="update"
          arg={active.item.ref}
          request={request(active.tool, active.item)}
          title={`Update ${active.item.kind}`}
          description={
            // The report checks shared-installer skills only.
            active.item.kind === "skill"
              ? `Update ${active.item.ref} for ${active.tool.name}. ${SHARED_SKILL_WARNING}`
              : `Update ${active.item.ref} for ${active.tool.name}.`
          }
          confirmLabel="Update"
          onClose={() => setActive(null)}
        />
      ) : null}
    </div>
  );
}
