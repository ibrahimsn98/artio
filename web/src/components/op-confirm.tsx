import type { OpResult } from "@/api/mutations";
import { useOpMutation } from "@/api/mutations";
import type { components } from "@/api/schema";
import { ConfirmActionDialog } from "@/components/confirm-action-dialog";
import { type Tab, targetFor } from "@/lib/capabilities";

type Tool = components["schemas"]["Tool"];
type Action = components["schemas"]["Action"];

// One confirmed operation: owns the mutation (invalidation and toasts) and
// the command preview, which is filled from the same `arg` the CLI would get.
// Mount it only while the operation is being confirmed; it is always open.
//
// onClose runs when the user dismisses it; onSuccess runs after a successful
// run and defaults to onClose (chained flows override it to close both steps).
// Those flows also pass their own returnFocus.
//
// deletes names the exact path the action deletes (a skill's directory or
// link). It is shown, as "This will delete:", in place of the capability's
// template, which only guesses the path.
//
// name fills the template's <name> when it also has a <source> for arg.
export function OpConfirm({
  tool,
  tab,
  action,
  arg,
  gitRef,
  name,
  deletes,
  request,
  title,
  description,
  destructive,
  confirmLabel,
  onClose,
  onSuccess,
  returnFocus,
}: {
  tool: Tool;
  tab: Tab;
  action: Action;
  arg: string;
  gitRef?: string;
  name?: string;
  deletes?: string;
  request: () => Promise<OpResult>;
  title: string;
  description: string;
  destructive?: boolean;
  confirmLabel: string;
  onClose: () => void;
  onSuccess?: () => void;
  returnFocus?: (event: Event) => void;
}) {
  const mutation = useOpMutation<void>({
    toolId: tool.id,
    kind: tab,
    toolName: tool.name,
    mutationFn: request,
  });
  return (
    <ConfirmActionDialog
      open
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
      onSuccess={onSuccess ?? onClose}
      returnFocus={returnFocus}
      title={title}
      description={description}
      destructive={destructive}
      confirmLabel={confirmLabel}
      mutation={mutation}
      {...(deletes
        ? { file: deletes, fileAction: "delete" as const }
        : targetFor(tool, tab, action, arg, { ref: gitRef, name }))}
    />
  );
}
