import { ApiError, UnreachableError } from "@/api/client";
import { errorMessage } from "@/components/error-state";
import type { UpdateStep } from "./update-queue";
import { requestUpdate } from "./update-request";

export type StepResult = {
  state: "waiting" | "running" | "done" | "failed" | "skipped";
  // Why it failed.
  error?: string;
  // The tool has to be restarted to notice.
  restart?: boolean;
};

// No later update can work either.
function isFinal(error: unknown): boolean {
  return (
    error instanceof UnreachableError ||
    (error instanceof ApiError && error.status === 401)
  );
}

// Runs the updates one at a time, because updates of one tool change the same
// files. A failed one does not stop the rest. stopped is asked before each.
export async function runUpdates(
  steps: UpdateStep[],
  opts: {
    onResult: (index: number, result: StepResult) => void;
    stopped: () => boolean;
  },
): Promise<StepResult[]> {
  const results: StepResult[] = steps.map(() => ({ state: "skipped" }));
  const set = (index: number, result: StepResult) => {
    results[index] = result;
    opts.onResult(index, result);
  };
  for (const [index, step] of steps.entries()) {
    if (opts.stopped()) break;
    set(index, { state: "running" });
    try {
      const { restartHint } = await requestUpdate(step.item);
      set(index, { state: "done", restart: restartHint });
    } catch (error) {
      set(index, { state: "failed", error: errorMessage(error) });
      if (isFinal(error)) break;
    }
  }
  return results;
}
