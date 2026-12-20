import { useQuery } from "@tanstack/react-query";
import { CircleArrowUpIcon } from "lucide-react";
import {
  type ComponentProps,
  createContext,
  type ReactNode,
  useContext,
  useState,
} from "react";
import { toolsQuery, updatesQuery } from "@/api/queries";
import type { components } from "@/api/schema";
import { Button } from "@/components/ui/button";
import { UpdateAllDialog } from "./update-all-dialog";
import { type UpdateStep, updateQueue } from "./update-queue";

type ToolId = components["schemas"]["ToolId"];

const UpdateAllContext = createContext<
  ((steps: UpdateStep[]) => void) | undefined
>(undefined);

// Holds the "Update all" dialog for the whole app: it has to outlive the page
// it was opened from, and the list of updates that gets empty behind it.
export function UpdateAllProvider({ children }: { children: ReactNode }) {
  const [steps, setSteps] = useState<UpdateStep[]>();
  return (
    <UpdateAllContext value={setSteps}>
      {children}
      {steps ? (
        <UpdateAllDialog steps={steps} onClose={() => setSteps(undefined)} />
      ) : null}
    </UpdateAllContext>
  );
}

// Opens the dialog for every update, or for one tool's. Not there for a single
// one, which has a button of its own.
export function UpdateAllButton({
  only,
  variant,
}: {
  only?: ToolId;
  variant?: ComponentProps<typeof Button>["variant"];
}) {
  const open = useContext(UpdateAllContext);
  if (!open) throw new Error("UpdateAllButton needs an UpdateAllProvider");
  const updates = useQuery(updatesQuery());
  const tools = useQuery(toolsQuery());
  const steps = updateQueue(updates.data?.items ?? [], tools.data ?? [], only);
  if (steps.length < 2) return null;
  return (
    <Button variant={variant} onClick={() => open(steps)}>
      <CircleArrowUpIcon aria-hidden="true" />
      Update all
    </Button>
  );
}
