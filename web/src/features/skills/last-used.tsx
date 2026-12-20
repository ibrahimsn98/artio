import { RelativeTime } from "@/components/relative-time";
import { count } from "@/lib/plural";
import type { Skill } from "./columns";

// Whether there is a record of when the tool's skills are used. One that has
// nothing on any skill counts as none, because "no recorded use" on every skill
// would make them all look safe to delete.
export function recordsUse(skills: Skill[]): boolean {
  return skills.some((s) => s.usage);
}

// When a skill was last used, for a tool that records it. Without a record it
// does not say "never": the tool may have started recording later.
export function LastUsed({
  usage,
  withCount = false,
}: {
  usage: Skill["usage"];
  withCount?: boolean;
}) {
  if (!usage) {
    return <span className="text-muted-foreground">No recorded use</span>;
  }
  return (
    <>
      <RelativeTime value={usage.lastUsedAt} />
      {withCount ? ` (${count(usage.count, "use")})` : null}
    </>
  );
}
