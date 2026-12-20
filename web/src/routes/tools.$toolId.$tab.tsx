import { useQuery } from "@tanstack/react-query";
import { createFileRoute, useNavigate } from "@tanstack/react-router";
import { toolsQuery, updatesQuery } from "@/api/queries";
import type { components } from "@/api/schema";
import { type TableSearch, tableSearchSchema } from "@/components/data-table";
import { ErrorState } from "@/components/error-state";
import { tabViews } from "@/components/tab-views";
import { Skeleton } from "@/components/ui/skeleton";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import {
  UndetectedState,
  UnsupportedState,
} from "@/components/unsupported-state";
import { CheckUpdatesButton } from "@/features/updates/check-updates-button";
import { lastCheck } from "@/features/updates/summary";
import { isTab, supports, TABS, tabTitle } from "@/lib/capabilities";
import { TOOL_NAMES } from "@/lib/tool-names";

type Tool = components["schemas"]["Tool"];

export const Route = createFileRoute("/tools/$toolId/$tab")({
  validateSearch: tableSearchSchema,
  loader: ({ context }) => {
    void context.queryClient.prefetchQuery(toolsQuery());
  },
  component: ToolPage,
});

function CheckUpdates({ tool }: { tool: Tool }) {
  const navigate = useNavigate();
  const updates = useQuery(updatesQuery());
  const items = (updates.data?.items ?? []).filter((i) => i.tool === tool.id);
  return (
    <CheckUpdatesButton
      label="Check updates"
      tool={tool}
      checkedAt={lastCheck(items)}
      onDetails={() =>
        void navigate({
          to: "/updates",
          // By state: what failed or is unknown comes before what is current.
          search: {
            all: true,
            sort: "state:asc",
            f: { tool: TOOL_NAMES[tool.id] },
          },
        })
      }
    />
  );
}

function ToolPage() {
  const { toolId, tab } = Route.useParams();
  const search = Route.useSearch();
  const navigate = Route.useNavigate();
  const tools = useQuery(toolsQuery());

  if (!isTab(tab)) {
    return (
      <ErrorState title="Unknown tab" error={new Error(`No tab "${tab}".`)} />
    );
  }
  const activeTab = tab;
  if (tools.isPending) return <Skeleton className="h-32 w-full" />;
  if (tools.isError)
    return (
      <ErrorState error={tools.error} onRetry={() => void tools.refetch()} />
    );
  const tool = tools.data.find((t) => t.id === toolId);
  if (!tool) {
    return (
      <ErrorState
        title="Unknown tool"
        error={new Error(`No tool "${toolId}".`)}
      />
    );
  }

  // Replace, not push: typing in the filter must not pile up history entries.
  const onSearchChange = (next: TableSearch) =>
    void navigate({ search: next, replace: true });
  const View = tabViews[activeTab];

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-start justify-between gap-x-4 gap-y-2">
        <div>
          <h2 className="text-lg font-semibold">{tool.name}</h2>
          <p className="text-sm text-muted-foreground" title={tool.configDir}>
            {tool.displayDir}
            {tool.version ? ` · ${tool.version}` : ""}
          </p>
        </div>
        <CheckUpdates tool={tool} />
      </div>
      <Tabs
        value={activeTab}
        onValueChange={(v) =>
          void navigate({
            to: "/tools/$toolId/$tab",
            params: { toolId, tab: v },
            search: {},
          })
        }
      >
        <TabsList>
          {TABS.map((t) => (
            <TabsTrigger key={t} value={t}>
              {tabTitle(t)}
            </TabsTrigger>
          ))}
        </TabsList>
        <TabsContent value={activeTab}>
          {!tool.detected ? (
            <UndetectedState tool={tool} />
          ) : !supports(tool, activeTab, "list") ? (
            <UnsupportedState tool={tool} kind={activeTab} />
          ) : (
            <View
              key={activeTab}
              tool={tool}
              search={search}
              onSearchChange={onSearchChange}
            />
          )}
        </TabsContent>
      </Tabs>
    </div>
  );
}
