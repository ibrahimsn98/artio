import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { createFileRoute } from "@tanstack/react-router";
import { toast } from "sonner";
import { api, unwrap } from "@/api/client";
import { toolsQuery } from "@/api/queries";
import type { components } from "@/api/schema";
import { type TableSearch, tableSearchSchema } from "@/components/data-table";
import { ErrorState, errorMessage } from "@/components/error-state";
import { tabViews } from "@/components/tab-views";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import {
  UndetectedState,
  UnsupportedState,
} from "@/components/unsupported-state";
import { supports, type Tab } from "@/lib/capabilities";

type Tool = components["schemas"]["Tool"];

const TABS: Tab[] = ["marketplaces", "plugins", "skills", "mcp"];
const TAB_TITLES: Record<Tab, string> = {
  marketplaces: "Marketplaces",
  plugins: "Plugins",
  skills: "Skills",
  mcp: "MCP servers",
};

export const Route = createFileRoute("/tools/$toolId/$tab")({
  validateSearch: tableSearchSchema,
  loader: ({ context }) => {
    void context.queryClient.prefetchQuery(toolsQuery());
  },
  component: ToolPage,
});

function CheckUpdates({ tool }: { tool: Tool }) {
  const qc = useQueryClient();
  const check = useMutation({
    mutationFn: async () =>
      unwrap(await api.POST("/updates/check", { body: { tools: [tool.id] } })),
    onSuccess: (report) => {
      qc.setQueryData(["updates"], report);
      const n = report.items.filter((i) => i.state === "available").length;
      toast.success(`Checked ${tool.name}: ${n} update(s) available.`);
    },
    onError: (e: Error) => toast.error(errorMessage(e)),
  });
  return (
    <Button
      variant="outline"
      disabled={check.isPending || !tool.detected}
      onClick={() => check.mutate()}
    >
      {check.isPending ? "Checking..." : "Check updates"}
    </Button>
  );
}

function ToolPage() {
  const { toolId, tab } = Route.useParams();
  const search = Route.useSearch();
  const navigate = Route.useNavigate();
  const tools = useQuery(toolsQuery());

  if (!TABS.includes(tab as Tab)) {
    return (
      <ErrorState title="Unknown tab" error={new Error(`No tab "${tab}".`)} />
    );
  }
  const activeTab = tab as Tab;
  if (tools.isPending) return <Skeleton className="h-32 w-full" />;
  if (tools.isError) return <ErrorState error={tools.error} />;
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
      <div className="flex items-start justify-between gap-4">
        <div>
          <h2 className="text-lg font-semibold">{tool.name}</h2>
          <p className="text-sm text-muted-foreground">
            {tool.configDir}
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
              {TAB_TITLES[t]}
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
