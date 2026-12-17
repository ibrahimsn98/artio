import {
  type UseMutationResult,
  useMutation,
  useQueryClient,
} from "@tanstack/react-query";
import { toast } from "sonner";
import type { Tab } from "@/lib/capabilities";
import type { ApiError } from "./client";
import type { components } from "./schema";

export type OpResult = components["schemas"]["OpResult"];

export function useOpMutation<TVars>(opts: {
  toolId: string;
  kind: Tab;
  toolName: string;
  mutationFn: (v: TVars) => Promise<OpResult>;
}): UseMutationResult<OpResult, ApiError | Error, TVars> {
  const qc = useQueryClient();
  return useMutation<OpResult, ApiError | Error, TVars>({
    mutationFn: opts.mutationFn,
    onSuccess: async (res) => {
      const invalidations = [
        qc.invalidateQueries({ queryKey: ["tool", opts.toolId, opts.kind] }),
        qc.invalidateQueries({ queryKey: ["updates"] }),
      ];
      if (opts.kind === "plugins") {
        invalidations.push(
          qc.invalidateQueries({ queryKey: ["tool", opts.toolId, "catalog"] }),
        );
      }
      if (res.restartHint) {
        toast.success(`Restart ${opts.toolName} to apply.`);
      } else {
        toast.success("Done.");
      }
      await Promise.all(invalidations);
    },
  });
}
