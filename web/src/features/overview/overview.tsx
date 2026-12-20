import { useQuery } from "@tanstack/react-query";
import { useNavigate } from "@tanstack/react-router";
import { toolsQuery, updatesQuery } from "@/api/queries";
import { ErrorState } from "@/components/error-state";
import { PageHeader } from "@/components/page-header";
import { Skeleton } from "@/components/ui/skeleton";
import { CheckUpdatesButton } from "@/features/updates/check-updates-button";
import { uncheckedOf } from "@/features/updates/links";
import { AttentionCard } from "./attention-card";
import { ToolCard } from "./tool-card";

export function Overview() {
  const navigate = useNavigate();
  const tools = useQuery(toolsQuery());
  const updates = useQuery(updatesQuery());
  if (tools.isPending) return <Skeleton className="h-32 w-full" />;
  if (tools.isError)
    return (
      <ErrorState error={tools.error} onRetry={() => void tools.refetch()} />
    );
  return (
    <div className="space-y-4">
      <PageHeader
        title="Overview"
        actions={
          <CheckUpdatesButton
            label="Check now"
            checkedAt={updates.data?.checkedAt}
            onDetails={() =>
              void navigate({ to: "/updates", search: uncheckedOf() })
            }
          />
        }
      />
      <AttentionCard />
      <div className="grid grid-cols-[repeat(auto-fill,minmax(min(100%,19rem),1fr))] gap-4">
        {tools.data.map((tool) => (
          <ToolCard
            key={tool.id}
            tool={tool}
            items={updates.data?.items.filter((i) => i.tool === tool.id) ?? []}
          />
        ))}
      </div>
    </div>
  );
}
