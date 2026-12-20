import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { renderHook, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http, type JsonBodyType } from "msw";
import type { ReactNode } from "react";
import { StrictMode, useState } from "react";
import { beforeEach, expect, it } from "vitest";
import { renderWithClient } from "@/test/render";
import { server } from "@/test/server";
import { type UpdatesSearch, UpdatesTable } from "./updates-table";
import { resetCheckOnOpen, useCheckOnOpen } from "./use-check-on-open";

const item = (over: Record<string, unknown>) => ({
  tool: "claude-code",
  kind: "plugin",
  ref: "p@m",
  current: "1.0.0",
  latest: "1.1.0",
  state: "available",
  ...over,
});

const report = (stale: boolean, items: unknown[] = []) => ({
  stale,
  checkedAt: "2026-12-16T10:00:00Z",
  items,
});

const ok = { commands: [], output: "", file: "", restartHint: false };

beforeEach(() => {
  resetCheckOnOpen();
  queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
});

function counting(stale: boolean) {
  const posts: unknown[] = [];
  server.use(
    http.get("/api/v1/updates", () => HttpResponse.json(report(stale))),
    http.post("/api/v1/updates/check", async ({ request }) => {
      posts.push(await request.text());
      return HttpResponse.json(report(false, [item({})]));
    }),
  );
  return posts;
}

let queryClient: QueryClient;

function Wrapper({ children }: { children: ReactNode }) {
  return (
    <StrictMode>
      <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
    </StrictMode>
  );
}

it("checks once on open when stale", async () => {
  const posts = counting(true);
  const { rerender } = renderHook(() => useCheckOnOpen(), {
    wrapper: Wrapper,
  });
  await waitFor(() => expect(posts).toHaveLength(1));
  await waitFor(() =>
    expect(
      (queryClient.getQueryData(["updates"]) as { stale: boolean }).stale,
    ).toBe(false),
  );
  rerender();
  rerender();
  await queryClient.invalidateQueries({ queryKey: ["updates"] });
  await new Promise((r) => setTimeout(r, 50));
  expect(posts).toHaveLength(1);
});

it("does not check when fresh", async () => {
  const posts = counting(false);
  renderHook(() => useCheckOnOpen(), { wrapper: Wrapper });
  await waitFor(() =>
    expect(queryClient.getQueryData(["updates"])).toBeTruthy(),
  );
  await new Promise((r) => setTimeout(r, 50));
  expect(posts).toHaveLength(0);
});

it("does not check while the updates query is errored", async () => {
  const posts: unknown[] = [];
  server.use(
    http.get("/api/v1/updates", () =>
      HttpResponse.json({ title: "no", status: 401 }, { status: 401 }),
    ),
    http.post("/api/v1/updates/check", async ({ request }) => {
      posts.push(await request.text());
      return HttpResponse.json(report(false));
    }),
  );
  renderHook(() => useCheckOnOpen(), { wrapper: Wrapper });
  await waitFor(() =>
    expect(queryClient.getQueryState(["updates"])?.status).toBe("error"),
  );
  await new Promise((r) => setTimeout(r, 50));
  expect(posts).toHaveLength(0);
});

function Host({ initial = {} }: { initial?: UpdatesSearch }) {
  const [search, setSearch] = useState<UpdatesSearch>(initial);
  return <UpdatesTable search={search} onSearchChange={setSearch} />;
}

function useReport() {
  server.use(
    http.get("/api/v1/updates", () =>
      HttpResponse.json(
        report(false, [
          item({}),
          item({
            ref: "weird",
            state: "unknown",
            latest: "",
            error: "Codex records no upstream version for plugins",
          }),
          item({
            ref: "broken",
            state: "error",
            latest: "",
            error: "git ls-remote failed",
          }),
        ]),
      ),
    ),
  );
}

it("updates table hides unknown by default", async () => {
  useReport();
  const user = userEvent.setup();
  renderWithClient(<Host />);
  expect(await screen.findByText("p@m")).toBeTruthy();
  expect(screen.queryByText("weird")).toBeNull();
  expect(screen.queryByText("broken")).toBeNull();

  await user.click(screen.getByRole("switch", { name: "Show all items" }));
  expect(await screen.findByText("weird")).toBeTruthy();
  expect(screen.getByText("broken")).toBeTruthy();
});

it("shows why an item is unknown or failed as visible text", async () => {
  useReport();
  renderWithClient(<Host initial={{ all: true }} />);
  const weird = (await screen.findByText("weird")).closest("tr") as HTMLElement;
  expect(
    within(weird).getByText("Codex records no upstream version for plugins"),
  ).toBeTruthy();
  const broken = screen.getByText("broken").closest("tr") as HTMLElement;
  expect(within(broken).getByText("git ls-remote failed")).toBeTruthy();
});

it("updates a plugin through a confirm with the real command", async () => {
  useReport();
  const bodies: string[] = [];
  server.use(
    http.post("/api/v1/tools/claude-code/plugins/:id/update", ({ params }) => {
      bodies.push(String(params.id));
      return HttpResponse.json(ok);
    }),
  );
  const user = userEvent.setup();
  renderWithClient(<Host />);
  await user.click(
    await screen.findByRole("button", { name: "Update p@m for Claude Code" }),
  );
  const dialog = await screen.findByRole("alertdialog");
  expect(
    within(dialog).getByText(
      "claude plugin marketplace update -- m && claude plugin update --scope user -- p@m",
    ),
  ).toBeTruthy();
  await user.click(within(dialog).getByRole("button", { name: "Update" }));
  await waitFor(() => expect(bodies).toEqual(["p@m"]));
});

it("offers update unless the item is up to date", async () => {
  server.use(
    http.get("/api/v1/updates", () =>
      HttpResponse.json(
        report(false, [
          item({ ref: "unknown@m", state: "unknown", latest: "" }),
          item({ ref: "current@m", state: "up-to-date" }),
        ]),
      ),
    ),
  );
  renderWithClient(<Host initial={{ all: true }} />);
  expect(await screen.findByText("current@m")).toBeTruthy();
  expect(
    screen.queryByRole("button", { name: /^Update current@m/ }),
  ).toBeNull();
  expect(
    screen.getByRole("button", { name: "Update unknown@m for Claude Code" }),
  ).toBeTruthy();
});

it("a skill update warns that it reaches every tool that links the skill", async () => {
  server.use(
    http.get("/api/v1/updates", () =>
      HttpResponse.json(report(false, [item({ kind: "skill", ref: "sk" })])),
    ),
  );
  const user = userEvent.setup();
  renderWithClient(<Host />);
  await user.click(
    await screen.findByRole("button", { name: "Update sk for Claude Code" }),
  );
  const dialog = await screen.findByRole("alertdialog");
  expect(
    within(dialog).getByText(
      "Update sk for Claude Code. Shared skill: updating it affects every tool that links it.",
    ),
  ).toBeTruthy();
});

it("check now posts without a body and shows the last checked time", async () => {
  useReport();
  const bodies: string[] = [];
  server.use(
    http.post("/api/v1/updates/check", async ({ request }) => {
      bodies.push(await request.text());
      return HttpResponse.json(report(false, [item({ ref: "fresh@m" })]));
    }),
  );
  const user = userEvent.setup();
  renderWithClient(<Host />);
  expect(await screen.findByText(/^Checked/)).toBeTruthy();
  await user.click(screen.getByRole("button", { name: "Check now" }));
  expect(await screen.findByText("fresh@m")).toBeTruthy();
  expect(bodies).toEqual([""]);
  const toast = (await screen.findByText("1 update available.")).closest(
    "[data-sonner-toast]",
  );
  expect(toast?.getAttribute("data-type")).toBe("success");
});

const serve = (body: JsonBodyType) =>
  server.use(http.get("/api/v1/updates", () => HttpResponse.json(body)));

it("says everything is up to date instead of showing no results", async () => {
  serve(report(false, [item({ state: "up-to-date" })]));
  renderWithClient(<Host />);
  expect(await screen.findByText("Everything is up to date.")).toBeTruthy();
  expect(screen.queryByText("No results.")).toBeNull();
  expect(screen.queryByRole("button", { name: "Show details" })).toBeNull();
});

it("says nothing was checked yet before the first check", async () => {
  serve({ stale: false, items: [] });
  renderWithClient(<Host />);
  expect(await screen.findByText("Not checked yet.")).toBeTruthy();
});

it("says what could not be checked and shows the reasons on request", async () => {
  serve(
    report(false, [
      item({ ref: "broken", state: "error", error: "git ls-remote failed" }),
    ]),
  );
  const user = userEvent.setup();
  renderWithClient(<Host />);
  expect(await screen.findByText("Couldn't check 1 of 1 item.")).toBeTruthy();
  expect(screen.queryByText("git ls-remote failed")).toBeNull();
  await user.click(screen.getByRole("button", { name: "Show details" }));
  expect(await screen.findByText("git ls-remote failed")).toBeTruthy();
});

it("filters by tool", async () => {
  serve(
    report(false, [item({ ref: "mine" }), item({ tool: "codex", ref: "cx" })]),
  );
  const user = userEvent.setup();
  renderWithClient(<Host />);
  expect(await screen.findByText("mine")).toBeTruthy();
  await user.click(
    screen.getByRole("button", { name: "Tool", expanded: false }),
  );
  await user.click(await screen.findByRole("menuitemradio", { name: "Codex" }));
  expect(screen.getByText("cx")).toBeTruthy();
  expect(screen.queryByText("mine")).toBeNull();
});

it("shows a long revision shortened, with the full value in the title", async () => {
  const sha = "0123456789abcdef0123456789abcdef01234567";
  const next = "fedcba9876543210fedcba9876543210fedcba98";
  server.use(
    http.get("/api/v1/updates", () =>
      HttpResponse.json(
        report(false, [
          item({ kind: "marketplace", current: sha, latest: next }),
        ]),
      ),
    ),
  );
  renderWithClient(<Host />);
  const cur = await screen.findByText("0123456789ab");
  expect(cur.getAttribute("title")).toBe(sha);
  expect(screen.getByText("fedcba987654").getAttribute("title")).toBe(next);
  expect(screen.queryByText(sha)).toBeNull();
});

it("says under the name which tool and kind an update is for", async () => {
  server.use(
    http.get("/api/v1/updates", () =>
      HttpResponse.json(
        report(false, [item({ tool: "omp", kind: "skill", ref: "pdf" })]),
      ),
    ),
  );
  renderWithClient(<Host />);
  const name = await screen.findByText("pdf");
  expect(within(name).getByText("OMP · skill")).toBeTruthy();
});

it("filters by the state as it is shown", async () => {
  useReport();
  const user = userEvent.setup();
  renderWithClient(<Host initial={{ all: true }} />);
  await screen.findByText("broken");
  await user.type(screen.getByLabelText("Filter items"), "check failed");
  expect(screen.getByText("broken")).toBeTruthy();
  expect(screen.queryByText("weird")).toBeNull();
});

it("shows the state only among all items: without them it is always the same", async () => {
  useReport();
  const user = userEvent.setup();
  // A link that sorts by the column that is not there.
  renderWithClient(<Host initial={{ sort: "state:asc" }} />);
  await screen.findByText("p@m");
  const headers = () =>
    screen.getAllByRole("columnheader").map((h) => h.textContent);
  expect(headers()).not.toContain("State");
  await user.click(screen.getByRole("switch", { name: "Show all items" }));
  expect(headers()).toContain("State");
});

it("the confirm takes the keyboard focus and gives it back", async () => {
  useReport();
  const user = userEvent.setup();
  renderWithClient(<Host />);
  const update = await screen.findByRole("button", {
    name: "Update p@m for Claude Code",
  });
  await user.click(update);
  const dialog = await screen.findByRole("alertdialog");
  const cancel = within(dialog).getByRole("button", { name: "Cancel" });
  await waitFor(() => expect(document.activeElement).toBe(cancel));
  await user.keyboard("{Enter}");
  expect(screen.queryByRole("alertdialog")).toBeNull();
  await waitFor(() => expect(document.activeElement).toBe(update));
});
