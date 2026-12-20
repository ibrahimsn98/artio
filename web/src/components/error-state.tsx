import { CircleAlertIcon, UnplugIcon } from "lucide-react";
import { UnreachableError } from "@/api/client";
import { EmptyState } from "@/components/empty-state";
import { Button } from "@/components/ui/button";

export function errorMessage(error: unknown): string {
  return error instanceof Error ? error.message : "Something went wrong.";
}

export function ErrorState({
  error,
  title = "Something went wrong",
  onRetry,
}: {
  error: unknown;
  title?: string;
  onRetry?: () => void;
}) {
  const unreachable = error instanceof UnreachableError;
  return (
    <div role="alert" className="rounded-xl border bg-card">
      <EmptyState
        icon={unreachable ? UnplugIcon : CircleAlertIcon}
        title={unreachable ? "Can't reach artio" : title}
        action={
          onRetry ? (
            <Button variant="outline" onClick={onRetry}>
              Try again
            </Button>
          ) : null
        }
      >
        {unreachable ? (
          <>
            Is <code className="font-mono">artio serve</code> still running in
            your terminal?
          </>
        ) : (
          errorMessage(error)
        )}
      </EmptyState>
    </div>
  );
}
