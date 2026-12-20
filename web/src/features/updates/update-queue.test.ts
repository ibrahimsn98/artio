import { expect, it } from "vitest";
import { toolById, tools } from "@/test/fixtures";
import type { UpdateStatus } from "./columns";
import { updateQueue } from "./update-queue";

const item = (over: Partial<UpdateStatus>): UpdateStatus => ({
  tool: "claude-code",
  kind: "plugin",
  ref: "p@m",
  current: "1",
  latest: "2",
  state: "available",
  ...over,
});

const names = (steps: ReturnType<typeof updateQueue>) =>
  steps.map((s) => `${s.tool.id} ${s.item.kind} ${s.item.ref}`);

it("runs plugins, then marketplaces, then skills", () => {
  const steps = updateQueue(
    [
      item({ kind: "skill", ref: "pdf" }),
      item({ kind: "marketplace", ref: "other" }),
      item({ ref: "p@m" }),
    ],
    tools,
  );
  expect(names(steps)).toEqual([
    "claude-code plugin p@m",
    "claude-code marketplace other",
    "claude-code skill pdf",
  ]);
});

it("leaves out a marketplace that a plugin update refreshes anyway", () => {
  const steps = updateQueue(
    [
      item({ kind: "marketplace", ref: "m" }),
      item({ ref: "p@m" }),
      // The same name in another tool is another marketplace.
      item({ tool: "omp", kind: "marketplace", ref: "m" }),
    ],
    tools,
  );
  expect(names(steps)).toEqual(["claude-code plugin p@m", "omp marketplace m"]);
  expect(steps[0]?.refreshes).toBe("m");
});

it("names a marketplace only when it has an update itself", () => {
  const steps = updateQueue(
    [item({ kind: "marketplace", ref: "m", state: "up-to-date" }), item({})],
    tools,
  );
  expect(steps[0]?.refreshes).toBeUndefined();
});

it("updates a shared skill once and names the other tools it reaches", () => {
  const steps = updateQueue(
    [
      item({ tool: "codex", kind: "skill", ref: "pdf" }),
      item({ tool: "omp", kind: "skill", ref: "pdf" }),
      // Reached too, whatever its own check said.
      item({ tool: "pi", kind: "skill", ref: "pdf", state: "unknown" }),
    ],
    tools,
  );
  expect(names(steps)).toEqual(["codex skill pdf"]);
  expect(steps[0]?.sharedWith.map((t) => t.id)).toEqual(["omp", "pi"]);
});

it("takes only what is known to have an update", () => {
  const steps = updateQueue(
    [
      item({ ref: "a@m", state: "unknown" }),
      item({ ref: "b@m", state: "error" }),
      item({ ref: "c@m", state: "up-to-date" }),
    ],
    tools,
  );
  expect(steps).toEqual([]);
});

it("takes only what its tool can update", () => {
  const claude = toolById("claude-code");
  const readOnly = {
    ...claude,
    capabilities: claude.capabilities.map((c) =>
      c.action === "update" ? { ...c, supported: false } : c,
    ),
  };
  expect(updateQueue([item({})], [readOnly])).toEqual([]);
  expect(updateQueue([item({})], [{ ...claude, detected: false }])).toEqual([]);
  // Turned off in the settings: the report still has its items.
  expect(updateQueue([item({})], [])).toEqual([]);
});

it("can be limited to one tool, and still says whom a skill reaches", () => {
  const steps = updateQueue(
    [
      item({ ref: "p@m" }),
      item({ tool: "codex", kind: "skill", ref: "pdf" }),
      item({ tool: "omp", kind: "skill", ref: "pdf" }),
    ],
    tools,
    "omp",
  );
  expect(names(steps)).toEqual(["omp skill pdf"]);
  expect(steps[0]?.sharedWith.map((t) => t.id)).toEqual(["codex"]);
});
