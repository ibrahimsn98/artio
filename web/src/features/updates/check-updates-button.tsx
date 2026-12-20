import { RefreshCwIcon } from "lucide-react";
import { toast } from "sonner";
import { useCheckUpdates } from "@/api/check-updates";
import type { components } from "@/api/schema";
import { RelativeTime } from "@/components/relative-time";
import { Button } from "@/components/ui/button";
import { summarize } from "./summary";

type Tool = components["schemas"]["Tool"];

// A message with a link stays long enough to read and reach it.
const DETAILS_DURATION = 10_000;

// Checks one tool (or all), says what came out of it, and shows when the last
// check was. onDetails, if given, leads from an incomplete check to the reasons.
export function CheckUpdatesButton({
  label,
  tool,
  checkedAt,
  onDetails,
}: {
  label: string;
  tool?: Tool;
  checkedAt?: string;
  onDetails?: () => void;
}) {
  const check = useCheckUpdates({
    tools: tool ? [tool.id] : undefined,
    onSuccess: (report) => {
      // The report covers every tool, also after a check of one.
      const items = tool
        ? report.items.filter((i) => i.tool === tool.id)
        : report.items;
      const { text, complete } = summarize(items, tool?.name);
      if (complete) {
        toast.success(text);
      } else if (onDetails) {
        toast.warning(text, {
          duration: DETAILS_DURATION,
          action: { label: "Show details", onClick: onDetails },
        });
      } else {
        toast.warning(text);
      }
    },
  });
  return (
    <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
      {checkedAt ? (
        <span className="text-sm text-muted-foreground">
          Checked <RelativeTime value={checkedAt} />
        </span>
      ) : null}
      <Button
        variant="outline"
        disabled={check.isPending || tool?.detected === false}
        onClick={() => check.mutate()}
      >
        <RefreshCwIcon
          aria-hidden="true"
          className={check.isPending ? "motion-safe:animate-spin" : ""}
        />
        {check.isPending ? "Checking..." : label}
      </Button>
    </div>
  );
}
