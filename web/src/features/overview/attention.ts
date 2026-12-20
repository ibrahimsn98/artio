import type { UpdateStatus } from "@/features/updates/columns";

// One line of the card at the top of the Overview, and the items it is about.
export type Notice = {
  kind: "updates" | "unchecked";
  items: UpdateStatus[];
};

// What needs attention, most important first. Nothing: an empty list.
//
// "unknown" is left out: some plugins can never be checked, and a line about
// them would never go away.
export function attention(items: UpdateStatus[]): Notice[] {
  const notices: Notice[] = [
    { kind: "updates", items: items.filter((i) => i.state === "available") },
    { kind: "unchecked", items: items.filter((i) => i.state === "error") },
  ];
  return notices.filter((n) => n.items.length > 0);
}
