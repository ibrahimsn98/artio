import { useQuery } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { resourceQuery } from "@/api/queries";
import type { components } from "@/api/schema";
import { StatusBadge } from "@/components/status-badge";
import { ToolFolder } from "@/components/tool-folder";
import { ToolTile } from "@/components/tool-tile";
import { Badge } from "@/components/ui/badge";
import { Card } from "@/components/ui/card";
import { Skeleton } from "@/components/ui/skeleton";
import type { UpdateStatus } from "@/features/updates/columns";
import { uncheckedOf, updatesOf } from "@/features/updates/links";
import { landingTab, supports, type Tab } from "@/lib/capabilities";
import { count, plural } from "@/lib/plural";

type Tool = components["schemas"]["Tool"];

const COUNTED: { tab: Tab; noun: string }[] = [
  { tab: "plugins", noun: "Plugin" },
  { tab: "skills", noun: "Skill" },
  { tab: "mcp", noun: "MCP server" },
];

function Count({ tool, tab, noun }: { tool: Tool; tab: Tab; noun: string }) {
  const list = useQuery(resourceQuery(tool.id, tab));
  const n = list.data?.length;
  return (
    <Link
      to="/tools/$toolId/$tab"
      params={{ toolId: tool.id, tab }}
      className="flex-auto px-4 py-3 whitespace-nowrap outline-none hover:bg-accent focus-visible:bg-accent focus-visible:ring-3 focus-visible:ring-ring/50 focus-visible:ring-inset"
    >
      <span className="flex h-7 items-center text-xl font-semibold tabular-nums">
        {list.isPending ? <Skeleton className="h-5 w-7" /> : (n ?? "?")}
      </span>{" "}
      <span className="block text-muted-foreground">
        {plural(n ?? 0, noun)}
      </span>
    </Link>
  );
}

const badgeLink =
  "rounded-full outline-none hover:opacity-75 focus-visible:ring-3 focus-visible:ring-ring/50";

// The most important thing the last check found for the tool.
function ToolState({ tool, items }: { tool: Tool; items: UpdateStatus[] }) {
  const available = items.filter((i) => i.state === "available").length;
  const current = items.filter((i) => i.state === "up-to-date").length;
  const unchecked = items.length - available - current;
  if (available > 0) {
    return (
      <Link to="/updates" search={updatesOf(tool.id)} className={badgeLink}>
        <StatusBadge state="available">
          {count(available, "update")}
        </StatusBadge>
      </Link>
    );
  }
  if (unchecked > 0) {
    return (
      <Link to="/updates" search={uncheckedOf(tool.id)} className={badgeLink}>
        <StatusBadge state="unknown">{`${unchecked} not checked`}</StatusBadge>
      </Link>
    );
  }
  return current > 0 ? <StatusBadge state="up-to-date" /> : null;
}

// A tool at a glance. items are its own lines of the update report.
export function ToolCard({
  tool,
  items,
}: {
  tool: Tool;
  items: UpdateStatus[];
}) {
  return (
    <Card className="gap-0 py-0">
      <div className="flex items-center gap-3 p-4">
        <ToolTile
          id={tool.id}
          size="lg"
          className={tool.detected ? "" : "opacity-45"}
        />
        <div className="min-w-0 flex-1">
          <div className="flex items-center justify-between gap-2">
            <h3 className="truncate text-base font-semibold">
              <Link
                to="/tools/$toolId/$tab"
                params={{ toolId: tool.id, tab: landingTab(tool) }}
                className="hover:underline"
              >
                {tool.name}
              </Link>
            </h3>
            {tool.detected ? (
              <ToolState tool={tool} items={items} />
            ) : (
              <Badge variant="secondary" className="text-muted-foreground">
                Not found
              </Badge>
            )}
          </div>
          <ToolFolder tool={tool} className="truncate" />
        </div>
      </div>
      <div className="mt-auto flex divide-x divide-border border-t">
        {tool.detected ? (
          COUNTED.filter(({ tab }) => supports(tool, tab, "list")).map((c) => (
            <Count key={c.tab} tool={tool} {...c} />
          ))
        ) : (
          <p className="px-4 py-3 text-muted-foreground">
            Installed somewhere else?{" "}
            <Link
              to="/settings"
              search={{ tool: tool.id }}
              className="text-link hover:underline"
            >
              Set its folder
            </Link>
          </p>
        )}
      </div>
    </Card>
  );
}
