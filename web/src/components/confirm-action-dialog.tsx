import type { UseMutationResult } from "@tanstack/react-query";
import { Loader2Icon } from "lucide-react";
import { useRef } from "react";
import { ApiError } from "@/api/client";
import type { OpResult } from "@/api/mutations";
import {
  AlertDialog,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog";
import { Button } from "@/components/ui/button";
import { useReturnFocus } from "@/lib/use-return-focus";

function MutationError({ error }: { error: ApiError | Error }) {
  const problem = error instanceof ApiError ? error.problem : undefined;
  return (
    <div role="alert" className="space-y-2 rounded-md border p-3 text-sm">
      {problem ? (
        <>
          <p className="font-medium">{problem.title}</p>
          {problem.detail ? (
            <pre className="max-h-48 overflow-auto whitespace-pre-wrap rounded bg-muted p-2 text-xs">
              {problem.detail}
            </pre>
          ) : null}
        </>
      ) : (
        <p>{error.message}</p>
      )}
    </div>
  );
}

// One thing the action touches: what happens to it, then its exact text.
function Target({ label, text }: { label: string; text: string }) {
  return (
    <div className="space-y-1 text-sm">
      <p className="text-muted-foreground">{label}</p>
      <code className="block break-all rounded bg-muted p-2 font-mono text-xs">
        {text}
      </code>
    </div>
  );
}

export function ConfirmActionDialog({
  open,
  onOpenChange,
  title,
  description,
  command,
  file,
  fileAction = "edit",
  destructive,
  confirmLabel,
  mutation,
  onSuccess,
  returnFocus,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  title: string;
  description: string;
  command?: string;
  file?: string;
  // What happens to file: edited (a config file) or deleted (a skill).
  fileAction?: "edit" | "delete";
  destructive?: boolean;
  confirmLabel: string;
  mutation: UseMutationResult<OpResult, ApiError | Error, void>;
  // Defaults to closing the dialog; flows that chain dialogs override it.
  onSuccess?: () => void;
  // For a later step of a flow, whose own opener is gone: the first step's.
  returnFocus?: (event: Event) => void;
}) {
  // The mutation's pending flag updates asynchronously; this ref makes a
  // second click in the same tick a no-op.
  const inFlight = useRef(false);
  const returnToOpener = useReturnFocus();
  const pending = mutation.isPending;

  const close = () => {
    mutation.reset();
    onOpenChange(false);
  };

  const confirm = () => {
    if (inFlight.current || pending) return;
    inFlight.current = true;
    mutation.mutate(undefined, {
      onSuccess: () => {
        mutation.reset();
        if (onSuccess) onSuccess();
        else onOpenChange(false);
      },
      onSettled: () => {
        inFlight.current = false;
      },
    });
  };

  return (
    <AlertDialog
      open={open}
      // A command can run for minutes: Escape and the overlay cannot dismiss
      // the dialog mid-request.
      onOpenChange={(next) => {
        if (next || pending || inFlight.current) return;
        close();
      }}
    >
      <AlertDialogContent onCloseAutoFocus={returnFocus ?? returnToOpener}>
        <AlertDialogHeader>
          <AlertDialogTitle>{title}</AlertDialogTitle>
          <AlertDialogDescription>{description}</AlertDialogDescription>
        </AlertDialogHeader>
        {file ? (
          <Target
            label={
              fileAction === "delete" ? "This will delete:" : "This will edit:"
            }
            text={file}
          />
        ) : null}
        {command ? (
          <Target
            label={file ? "Then it will run:" : "This will run:"}
            text={command}
          />
        ) : null}
        {mutation.error ? <MutationError error={mutation.error} /> : null}
        <AlertDialogFooter>
          <AlertDialogCancel disabled={pending}>Cancel</AlertDialogCancel>
          <Button
            variant={destructive ? "destructive" : "default"}
            disabled={pending}
            onClick={confirm}
          >
            {pending ? (
              <>
                <Loader2Icon className="animate-spin" />
                Running…
              </>
            ) : (
              confirmLabel
            )}
          </Button>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
}
