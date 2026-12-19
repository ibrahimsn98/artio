import { expect, it } from "vitest";
import type { UpdateStatus } from "./columns";
import { lastCheck, summarize } from "./summary";

const items = (...states: UpdateStatus["state"][]): UpdateStatus[] =>
  states.map((state, i) => ({
    tool: "pi",
    kind: "plugin",
    ref: `p${i}`,
    current: "1",
    latest: "2",
    state,
  }));

it.each([
  {
    name: "nothing installed",
    given: items(),
    tool: "Nothing to check for Pi.",
    every: "Nothing to check.",
    complete: true,
  },
  {
    name: "all current",
    given: items("up-to-date", "up-to-date"),
    tool: "Pi is up to date.",
    every: "Everything is up to date.",
    complete: true,
  },
  {
    name: "one update",
    given: items("available", "up-to-date"),
    tool: "1 update available for Pi.",
    every: "1 update available.",
    complete: true,
  },
  {
    name: "several updates",
    given: items("available", "available"),
    tool: "2 updates available for Pi.",
    every: "2 updates available.",
    complete: true,
  },
  {
    name: "nothing could be checked",
    given: items("unknown", "error"),
    tool: "Couldn't check 2 of 2 items for Pi.",
    every: "Couldn't check 2 of 2 items.",
    complete: false,
  },
  {
    name: "the only item could not be checked",
    given: items("error"),
    tool: "Couldn't check 1 of 1 item for Pi.",
    every: "Couldn't check 1 of 1 item.",
    complete: false,
  },
  {
    name: "some could not be checked, the rest are current",
    given: items("unknown", "up-to-date", "up-to-date"),
    tool: "No updates found for Pi. Couldn't check 1 of 3 items.",
    every: "No updates found. Couldn't check 1 of 3 items.",
    complete: false,
  },
  {
    name: "updates, and some could not be checked",
    given: items("available", "error", "unknown"),
    tool: "1 update available for Pi. Couldn't check 2 of 3 items.",
    every: "1 update available. Couldn't check 2 of 3 items.",
    complete: false,
  },
])("summarizes: $name", ({ given, tool, every, complete }) => {
  expect(summarize(given, "Pi")).toEqual({ text: tool, complete });
  expect(summarize(given)).toEqual({ text: every, complete });
});

it("lastCheck is the newest check time of the items", () => {
  const [a, b, c] = items("up-to-date", "unknown", "available");
  expect(
    lastCheck([
      { ...a, checkedAt: "2026-12-16T10:00:00Z" } as UpdateStatus,
      // Later, although it sorts first as text.
      { ...b, checkedAt: "2026-12-16T09:30:00-02:00" } as UpdateStatus,
      c as UpdateStatus,
    ]),
  ).toBe("2026-12-16T09:30:00-02:00");
  expect(lastCheck(items("unknown"))).toBeUndefined();
  expect(lastCheck([])).toBeUndefined();
});
