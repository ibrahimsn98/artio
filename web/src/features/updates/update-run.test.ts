import { HttpResponse, http } from "msw";
import { expect, it } from "vitest";
import { tools } from "@/test/fixtures";
import { server } from "@/test/server";
import type { UpdateStatus } from "./columns";
import { updateQueue } from "./update-queue";
import { runUpdates, type StepResult } from "./update-run";

const plugin = (ref: string): UpdateStatus => ({
  tool: "claude-code",
  kind: "plugin",
  ref,
  current: "1",
  latest: "2",
  state: "available",
});
const steps = updateQueue([plugin("a@m"), plugin("b@m"), plugin("c@m")], tools);
const ok = { commands: [], output: "", file: "", restartHint: true };

// Answers each plugin update, and records the order and how many overlap.
function answer(reply: (id: string) => Response) {
  const log = { order: [] as string[], most: 0 };
  let running = 0;
  server.use(
    http.post("/api/v1/tools/claude-code/plugins/:id/update", async (req) => {
      const id = String(req.params.id);
      log.order.push(id);
      log.most = Math.max(log.most, ++running);
      await new Promise((r) => setTimeout(r, 5));
      running--;
      return reply(id);
    }),
  );
  return log;
}

const states = (results: StepResult[]) => results.map((r) => r.state);

it("runs one update at a time, in order, and reports each step", async () => {
  const log = answer(() => HttpResponse.json(ok));
  const seen: string[] = [];
  const results = await runUpdates(steps, {
    onResult: (i, r) => seen.push(`${i} ${r.state}`),
    stopped: () => false,
  });
  expect(log).toEqual({ order: ["a@m", "b@m", "c@m"], most: 1 });
  expect(states(results)).toEqual(["done", "done", "done"]);
  expect(results.every((r) => r.restart)).toBe(true);
  expect(seen).toEqual([
    "0 running",
    "0 done",
    "1 running",
    "1 done",
    "2 running",
    "2 done",
  ]);
});

it("goes on after a failure and keeps its reason", async () => {
  answer((id) =>
    id === "b@m"
      ? HttpResponse.json(
          { title: "Command failed", status: 502, detail: "no network" },
          { status: 502 },
        )
      : HttpResponse.json(ok),
  );
  const results = await runUpdates(steps, {
    onResult: () => {},
    stopped: () => false,
  });
  expect(states(results)).toEqual(["done", "failed", "done"]);
  expect(results[1]?.error).toBe("no network");
});

it("stops after the running update when asked to", async () => {
  const log = answer(() => HttpResponse.json(ok));
  const results = await runUpdates(steps, {
    onResult: () => {},
    stopped: () => log.order.length === 1,
  });
  expect(log.order).toEqual(["a@m"]);
  expect(states(results)).toEqual(["done", "skipped", "skipped"]);
});

it.each([
  { name: "artio does not answer", reply: () => HttpResponse.error() },
  {
    name: "the session has ended",
    reply: () =>
      HttpResponse.json({ title: "no", status: 401 }, { status: 401 }),
  },
])("gives up when $name", async ({ reply }) => {
  const log = answer(reply);
  const results = await runUpdates(steps, {
    onResult: () => {},
    stopped: () => false,
  });
  expect(log.order).toEqual(["a@m"]);
  expect(states(results)).toEqual(["failed", "skipped", "skipped"]);
});
