import { useQuery } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import {
  CircleAlertIcon,
  CircleArrowUpIcon,
  CircleCheckIcon,
  CircleHelpIcon,
  type LucideIcon,
} from "lucide-react";
import type { ReactNode } from "react";
import { updatesQuery } from "@/api/queries";
import { errorMessage } from "@/components/error-state";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Skeleton } from "@/components/ui/skeleton";
import type { UpdateStatus } from "@/features/updates/columns";
import { uncheckedOf } from "@/features/updates/links";
import { summarize } from "@/features/updates/summary";
import { UpdateAllButton } from "@/features/updates/update-all";
import { count } from "@/lib/plural";
import { TOOL_IDS, TOOL_NAMES } from "@/lib/tool-names";
import { attention, type Notice } from "./attention";

// "3 in Claude Code, 1 in OMP"
function perTool(items: UpdateStatus[]): string {
  return TOOL_IDS.map((id) => ({
    name: TOOL_NAMES[id],
    n: items.filter((i) => i.tool === id).length,
  }))
    .filter(({ n }) => n > 0)
    .map(({ name, n }) => `${n} in ${name}`)
    .join(", ");
}

function Line({
  icon: Icon,
  iconClassName = "text-muted-foreground",
  detail,
  actions,
  children,
}: {
  icon: LucideIcon;
  iconClassName?: string;
  detail?: string;
  actions?: ReactNode;
  children: ReactNode;
}) {
  return (
    <div className="flex flex-wrap items-center gap-x-4 gap-y-3 px-4 py-3">
      <div className="flex min-w-0 flex-1 basis-56 items-center gap-3">
        <Icon
          aria-hidden="true"
          className={`size-5 shrink-0 ${iconClassName}`}
        />
        <div className="min-w-0">
          <p className="font-medium">{children}</p>
          {detail ? <p className="text-muted-foreground">{detail}</p> : null}
        </div>
      </div>
      {actions ? <div className="flex gap-2">{actions}</div> : null}
    </div>
  );
}

function SeeWhy() {
  return (
    <Button variant="outline" asChild>
      <Link to="/updates" search={uncheckedOf()}>
        See why
      </Link>
    </Button>
  );
}

function NoticeLine({ notice: { kind, items } }: { notice: Notice }) {
  if (kind === "updates") {
    return (
      <Line
        icon={CircleArrowUpIcon}
        iconClassName="text-warning"
        detail={perTool(items)}
        actions={
          <>
            <Button variant="outline" asChild>
              <Link to="/updates">Review</Link>
            </Button>
            <UpdateAllButton />
          </>
        }
      >
        {`${count(items.length, "update")} available`}
      </Line>
    );
  }
  return (
    <Line icon={CircleHelpIcon} detail={perTool(items)} actions={<SeeWhy />}>
      {`Couldn't check ${count(items.length, "item")}`}
    </Line>
  );
}

function Lines() {
  const updates = useQuery(updatesQuery());
  if (updates.isPending) {
    return (
      <div className="px-4 py-3">
        <Skeleton className="h-5 w-48" />
      </div>
    );
  }
  if (updates.isError) {
    return (
      <Line
        icon={CircleAlertIcon}
        iconClassName="text-destructive"
        actions={
          <Button variant="outline" onClick={() => void updates.refetch()}>
            Try again
          </Button>
        }
      >
        {`Couldn't load updates: ${errorMessage(updates.error)}`}
      </Line>
    );
  }
  const { items, checkedAt } = updates.data;
  if (!checkedAt) {
    return <Line icon={CircleHelpIcon}>Not checked for updates yet.</Line>;
  }
  const notices = attention(items);
  if (notices.length > 0) {
    return notices.map((n) => <NoticeLine key={n.kind} notice={n} />);
  }
  const { text, complete } = summarize(items);
  const someCurrent = items.some((i) => i.state === "up-to-date");
  if (complete || someCurrent) {
    // Not complete: some items can never be checked, so "up to date" would
    // claim too much.
    return (
      <Line icon={CircleCheckIcon} iconClassName="text-success">
        {complete ? text : "No updates found."}
      </Line>
    );
  }
  return (
    <Line icon={CircleHelpIcon} actions={<SeeWhy />}>
      {text}
    </Line>
  );
}

// The first thing to read on the Overview: what there is to do, if anything.
export function AttentionCard() {
  return (
    <Card
      role="region"
      aria-label="Updates"
      className="gap-0 divide-y divide-border py-0"
    >
      <Lines />
    </Card>
  );
}
