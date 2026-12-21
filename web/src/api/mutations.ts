import {
  type UseMutationResult,
  useMutation,
  useQueryClient,
} from "@tanstack/react-query";
import { toast } from "sonner";
import type { Tab } from "@/lib/capabilities";
import { outputTail } from "@/lib/output";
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
      const title = res.restartHint
        ? `Restart ${opts.toolName} to apply.`
        : "Done.";
      // artio's notes, then what the command said ("already up to date", a
      // warning), as the CLI prints them.
      const description = [
        (res.notes ?? []).join("\n"),
        outputTail(res.output),
      ]
        .filter(Boolean)
        .join("\n\n");
      if (description) {
        toast.success(title, {
          description,
          classNames: { description: "whitespace-pre-line break-words" },
        });
      } else {
        toast.success(title);
      }
      await Promise.all(invalidations);
    },
  });
}
