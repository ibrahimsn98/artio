import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect } from "react";
import { toast } from "sonner";
import { api, unwrap } from "@/api/client";
import { updatesQuery } from "@/api/queries";
import { errorMessage } from "@/components/error-state";

// One automatic check per page load. A module-level flag, not a ref: StrictMode
// remounts and re-renders must not start a second one.
let checked = false;

// Test seam: a new page load.
export function resetCheckOnOpen(): void {
  checked = false;
}

// Mount once, in the root layout. When the cached report is stale it asks the
// server to re-check, then stores the fresh report. A failed query (e.g. a 401)
// has no data, so nothing runs.
export function useCheckOnOpen(): void {
  const qc = useQueryClient();
  const { data } = useQuery(updatesQuery());
  const stale = data?.stale === true;
  useEffect(() => {
    if (!stale || checked) return;
    checked = true;
    void api
      .POST("/updates/check")
      .then(unwrap)
      .then((report) => qc.setQueryData(updatesQuery().queryKey, report))
      .catch((e: unknown) => toast.error(errorMessage(e)));
  }, [stale, qc]);
}
