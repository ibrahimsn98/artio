import { expect, it } from "vitest";
import type { UpdateStatus } from "@/features/updates/columns";
import { attention } from "./attention";

const item = (ref: string, state: UpdateStatus["state"]): UpdateStatus => ({
  tool: "codex",
  kind: "plugin",
  ref,
  current: "1",
  latest: "2",
  state,
});

const current = item("current", "up-to-date");
const update = item("update", "available");
const failed = item("failed", "error");

it("has nothing to say when everything is current", () => {
  expect(attention([])).toEqual([]);
  expect(attention([current])).toEqual([]);
});

it("names the items that have an update", () => {
  expect(attention([current, update])).toEqual([
    { kind: "updates", items: [update] },
  ]);
});

it("names the items whose check failed", () => {
  expect(attention([current, failed])).toEqual([
    { kind: "unchecked", items: [failed] },
  ]);
});

it("puts updates before failed checks", () => {
  expect(attention([failed, current, update])).toEqual([
    { kind: "updates", items: [update] },
    { kind: "unchecked", items: [failed] },
  ]);
});

// Some plugins can never be checked. A line about them would never go away.
it("leaves out what cannot be checked at all", () => {
  const unknown = item("unknown", "unknown");
  expect(attention([unknown, current])).toEqual([]);
  expect(attention([unknown, failed])).toEqual([
    { kind: "unchecked", items: [failed] },
  ]);
});
