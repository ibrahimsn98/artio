import {
  type QueryClient,
  useMutation,
  useQueryClient,
} from "@tanstack/react-query";
import { toast } from "sonner";
import { errorMessage } from "@/components/error-state";
import { api, unwrap } from "./client";
import { updatesQuery } from "./queries";
import type { components } from "./schema";

type ToolId = components["schemas"]["ToolId"];
type UpdateReport = components["schemas"]["UpdateReport"];

// POST /updates/check (all tools, or just `tools`), then store the report as
// the ["updates"] data.
export async function checkUpdates(
  qc: QueryClient,
  tools?: ToolId[],
): Promise<UpdateReport> {
  const report = unwrap(
    tools
      ? await api.POST("/updates/check", { body: { tools } })
      : await api.POST("/updates/check"),
  );
  qc.setQueryData(updatesQuery().queryKey, report);
  return report;
}

// The same check as a mutation that toasts its error.
export function useCheckUpdates(opts?: {
  tools?: ToolId[];
  onSuccess?: (report: UpdateReport) => void;
}) {
  const qc = useQueryClient();
  return useMutation<UpdateReport, Error>({
    mutationFn: () => checkUpdates(qc, opts?.tools),
    onSuccess: (report) => opts?.onSuccess?.(report),
    onError: (e) => toast.error(errorMessage(e)),
  });
}
