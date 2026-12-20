import type { UpdateStatus } from "./columns";

const count = (n: number, noun: string) => `${n} ${noun}${n === 1 ? "" : "s"}`;

// What a check found, in words. toolName limits the wording to one tool;
// without it the items are every tool's. Not complete means the check got no
// answer for some items, so "no updates" would claim too much.
export function summarize(
  items: UpdateStatus[],
  toolName?: string,
): { text: string; complete: boolean } {
  const suffix = toolName ? ` for ${toolName}` : "";
  const available = items.filter((i) => i.state === "available").length;
  const current = items.filter((i) => i.state === "up-to-date").length;
  const unchecked = items.length - available - current;

  const missed = `Couldn't check ${unchecked} of ${count(items.length, "item")}`;

  if (items.length === 0) {
    return { text: `Nothing to check${suffix}.`, complete: true };
  }
  if (unchecked === items.length) {
    return { text: `${missed}${suffix}.`, complete: false };
  }
  const found = available
    ? `${count(available, "update")} available${suffix}.`
    : `No updates found${suffix}.`;
  if (unchecked > 0) return { text: `${found} ${missed}.`, complete: false };
  if (available > 0) return { text: found, complete: true };
  return { text: `${toolName ?? "Everything"} is up to date.`, complete: true };
}

// The newest check time among items. A tool can be checked on its own after the
// report's own time, which only a check of every tool moves.
export function lastCheck(items: UpdateStatus[]): string | undefined {
  return items
    .flatMap((i) => i.checkedAt ?? [])
    .sort((a, b) => Date.parse(a) - Date.parse(b))
    .at(-1);
}
