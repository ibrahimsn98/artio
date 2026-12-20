import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect } from "react";
import { mcpServerQuery } from "@/api/queries";
import { ErrorState } from "@/components/error-state";
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from "@/components/ui/sheet";
import { Skeleton } from "@/components/ui/skeleton";
import { Table, TableBody, TableCell, TableRow } from "@/components/ui/table";
import { useReturnFocus } from "@/lib/use-return-focus";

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
    <section className="space-y-1">
      <h3 className="text-sm font-medium">{title}</h3>
      <Table aria-label={title}>
        <TableBody>
          {entries.map(([key, value]) => (
            <TableRow key={key}>
              <TableCell className="font-medium">{key}</TableCell>
              <TableCell className="whitespace-normal break-all font-mono text-xs">
                {value}
              </TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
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
  const returnFocus = useReturnFocus();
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
    <Sheet
      open
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
    >
      <SheetContent
        onCloseAutoFocus={returnFocus}
        className="overflow-auto p-4 sm:max-w-xl"
      >
        <SheetHeader className="p-0">
          <SheetTitle>{name}</SheetTitle>
          <SheetDescription>Secrets are shown unmasked.</SheetDescription>
        </SheetHeader>
        {query.isPending ? (
          <Skeleton className="h-32 w-full" />
        ) : query.isError ? (
          <ErrorState
            error={query.error}
            onRetry={() => void query.refetch()}
          />
        ) : (
          <div className="space-y-4">
            <Pairs title="Environment" values={server?.env} />
            <Pairs title="Headers" values={server?.headers} />
            {extra && Object.keys(extra).length > 0 ? (
              <section className="space-y-1">
                <h3 className="text-sm font-medium">Extra</h3>
                <pre className="overflow-auto rounded bg-muted p-2 text-xs">
                  {JSON.stringify(extra, null, 2)}
                </pre>
              </section>
            ) : null}
            {!server?.env && !server?.headers && !extra ? (
              <p className="text-sm text-muted-foreground">
                This server has no secrets.
              </p>
            ) : null}
          </div>
        )}
      </SheetContent>
    </Sheet>
  );
}
