import { useQuery } from "@tanstack/react-query";
import { createFileRoute, useNavigate } from "@tanstack/react-router";
import { resourceQuery, toolsQuery, updatesQuery } from "@/api/queries";
import type { components } from "@/api/schema";
import { type TableSearch, tableSearchSchema } from "@/components/data-table";
import { ErrorState } from "@/components/error-state";
import { PageHeader } from "@/components/page-header";
import { tabViews } from "@/components/tab-views";
import { ToolTile } from "@/components/tool-tile";
import { Skeleton } from "@/components/ui/skeleton";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import {
  UndetectedState,
  UnsupportedState,
} from "@/components/unsupported-state";
import { CheckUpdatesButton } from "@/features/updates/check-updates-button";
import { lastCheck } from "@/features/updates/summary";
import { isTab, supports, TABS, type Tab, tabTitle } from "@/lib/capabilities";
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

// How many items a tab holds. Hidden from screen readers: the tab keeps its
// plain name, and the open table states its count below the rows.
function TabCount({ tool, tab }: { tool: Tool; tab: Tab }) {
  const list = useQuery(resourceQuery(tool.id, tab));
  if (!list.data) return null;
  return (
    <span
      aria-hidden="true"
      className="rounded-full bg-muted px-1.5 text-xs font-normal text-muted-foreground tabular-nums max-sm:hidden"
    >
      {list.data.length}
    </span>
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
  // A tab the tool lacks is left out, unless its address was opened: then it
  // explains itself.
  const tabs = TABS.filter((t) => t === activeTab || supports(tool, t, "list"));

  return (
    <div className="space-y-4">
      <PageHeader
        icon={<ToolTile id={tool.id} size="lg" />}
        title={tool.name}
        subtitle={
          <p title={tool.configDir}>
            {tool.displayDir}
            {tool.version ? ` · ${tool.version}` : ""}
          </p>
        }
        actions={<CheckUpdates tool={tool} />}
      />
      <Tabs
        className="gap-4"
        value={activeTab}
        onValueChange={(v) =>
          void navigate({
            to: "/tools/$toolId/$tab",
            params: { toolId, tab: v },
            search: {},
          })
        }
      >
        <TabsList
          variant="line"
          className="w-full justify-start gap-3 overflow-x-auto sm:gap-4 lg:gap-6 overflow-y-hidden border-b p-0 [scrollbar-width:none]"
        >
          {tabs.map((t) => (
            <TabsTrigger
              key={t}
              value={t}
              className="h-full flex-none px-0 after:bottom-0! after:bg-primary"
            >
              {tabTitle(t)}
              {tool.detected && supports(tool, t, "list") ? (
                <TabCount tool={tool} tab={t} />
              ) : null}
            </TabsTrigger>
          ))}
        </TabsList>
        <TabsContent value={activeTab} tabIndex={-1}>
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
