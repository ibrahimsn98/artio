import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect } from "react";
import { mcpServerQuery } from "@/api/queries";
import { Detail, DetailList, DetailSheet } from "@/components/detail-sheet";
import { ErrorState } from "@/components/error-state";
import { Skeleton } from "@/components/ui/skeleton";

function Pairs({
  title,
  values,
}: {
  title: string;
  values: Record<string, string> | undefined;
}) {
  const entries = Object.entries(values ?? {});
  if (entries.length === 0) return null;
  return (
    <section className="space-y-2">
      <h3 className="font-semibold">{title}</h3>
      <DetailList>
        {entries.map(([key, value]) => (
          <Detail key={key} label={key}>
            <span className="font-mono text-xs">{value}</span>
          </Detail>
        ))}
      </DetailList>
    </section>
  );
}

// Read-only view of one server with its secrets unmasked. The revealed data
// lives only while this is mounted: the query is removed from the cache on
// close, so secrets never sit in the cache or in the list.
export function RevealSheet({
  toolId,
  name,
  onClose,
}: {
  toolId: string;
  name: string;
  onClose: () => void;
}) {
  const qc = useQueryClient();
  const options = mcpServerQuery(toolId, name, { reveal: true });
  const query = useQuery(options);
  useEffect(
    () => () => {
      qc.removeQueries({
        queryKey: mcpServerQuery(toolId, name, { reveal: true }).queryKey,
        exact: true,
      });
    },
    [qc, toolId, name],
  );
  const server = query.data;
  const extra = server?.extra;
  return (
    <DetailSheet
      title={name}
      description="Secrets are shown unmasked."
      onClose={onClose}
    >
      {query.isPending ? (
        <Skeleton className="h-32 w-full" />
      ) : query.isError ? (
        <ErrorState error={query.error} onRetry={() => void query.refetch()} />
      ) : (
        <>
          <Pairs title="Environment" values={server?.env} />
          <Pairs title="Headers" values={server?.headers} />
          {extra && Object.keys(extra).length > 0 ? (
            <section className="space-y-2">
              <h3 className="font-semibold">Extra</h3>
              <pre className="overflow-auto rounded-lg bg-muted p-3 text-xs">
                {JSON.stringify(extra, null, 2)}
              </pre>
            </section>
          ) : null}
          {!server?.env && !server?.headers && !extra ? (
            <p className="text-muted-foreground">This server has no secrets.</p>
          ) : null}
        </>
      )}
    </DetailSheet>
  );
}
