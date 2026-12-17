import { useQuery } from "@tanstack/react-query";
import { createFileRoute, Link } from "@tanstack/react-router";
import { resourceQuery, toolsQuery, updatesQuery } from "@/api/queries";
import type { components } from "@/api/schema";
import { ErrorState } from "@/components/error-state";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Skeleton } from "@/components/ui/skeleton";
import { UndetectedState } from "@/components/unsupported-state";
import { kindLabel, supports, type Tab } from "@/lib/capabilities";

type Tool = components["schemas"]["Tool"];

export const Route = createFileRoute("/")({
  component: Overview,
});

const COUNTED: Tab[] = ["plugins", "skills", "mcp"];

function landingTab(tool: Tool): Tab {
  const order: Tab[] = ["plugins", "marketplaces", "skills", "mcp"];
  return order.find((t) => supports(tool, t, "list")) ?? "plugins";
}

function Count({ tool, kind }: { tool: Tool; kind: Tab }) {
  const q = useQuery(resourceQuery(tool.id, kind));
  return (
    <div className="flex justify-between text-sm">
      <dt className="text-muted-foreground">{kindLabel(kind)}</dt>
      <dd>
        {q.isPending ? (
          <Skeleton className="h-4 w-6" />
        ) : q.isError ? (
          "?"
        ) : (
          q.data.length
        )}
      </dd>
    </div>
  );
}

function ToolCard({ tool, available }: { tool: Tool; available: number }) {
  return (
    <Card>
      <CardHeader>
        <CardTitle>
          <Link
            to="/tools/$toolId/$tab"
            params={{ toolId: tool.id, tab: landingTab(tool) }}
            className="hover:underline"
          >
            {tool.name}
          </Link>
        </CardTitle>
      </CardHeader>
      <CardContent>
        {tool.detected ? (
          <dl className="space-y-1">
            {COUNTED.filter((k) => supports(tool, k, "list")).map((kind) => (
              <Count key={kind} tool={tool} kind={kind} />
            ))}
            <div className="flex justify-between text-sm">
              <dt className="text-muted-foreground">updates available</dt>
              <dd>{available}</dd>
            </div>
          </dl>
        ) : (
          <UndetectedState tool={tool} />
        )}
      </CardContent>
    </Card>
  );
}

function Overview() {
  const tools = useQuery(toolsQuery());
  const updates = useQuery(updatesQuery());
  if (tools.isPending) return <Skeleton className="h-32 w-full" />;
  if (tools.isError) return <ErrorState error={tools.error} />;
  const availableFor = (id: string) =>
    updates.data?.items.filter((i) => i.tool === id && i.state === "available")
      .length ?? 0;
  return (
    <div className="space-y-4">
      <h2 className="text-lg font-semibold">Overview</h2>
      <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-3">
        {tools.data.map((tool) => (
          <ToolCard
            key={tool.id}
            tool={tool}
            available={availableFor(tool.id)}
          />
        ))}
      </div>
    </div>
  );
}
