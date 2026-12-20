import {
  CheckIcon,
  CircleAlertIcon,
  CircleArrowUpIcon,
  CircleHelpIcon,
  type LucideIcon,
} from "lucide-react";
import type { ReactNode } from "react";
import type { components } from "@/api/schema";
import { Badge } from "@/components/ui/badge";

export type UpdateState = components["schemas"]["UpdateState"];

// The one place that says how an update state looks and reads.
export const UPDATE_STATES: Record<
  UpdateState,
  { label: string; icon: LucideIcon; className: string }
> = {
  available: {
    label: "Update available",
    icon: CircleArrowUpIcon,
    className: "bg-warning-soft text-warning",
  },
  "up-to-date": {
    label: "Up to date",
    icon: CheckIcon,
    className: "bg-success-soft text-success",
  },
  unknown: {
    label: "Unknown",
    icon: CircleHelpIcon,
    className: "bg-muted text-muted-foreground",
  },
  error: {
    label: "Check failed",
    icon: CircleAlertIcon,
    className: "bg-destructive-soft text-destructive",
  },
};

// children replace the words when there is more to say, such as "3 updates".
export function StatusBadge({
  state,
  children,
}: {
  state: UpdateState;
  children?: ReactNode;
}) {
  const { label, icon: Icon, className } = UPDATE_STATES[state];
  return (
    <Badge className={className}>
      <Icon data-icon="inline-start" aria-hidden="true" />
      {children ?? label}
    </Badge>
  );
}
