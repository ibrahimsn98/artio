import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { RouterProvider } from "@tanstack/react-router";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { afterEach, expect, it } from "vitest";
import { App, createAppRouter } from "@/app";
import { DataTable } from "@/components/data-table";
import { type TabViewProps, tabViews } from "@/components/tab-views";
import { ThemeProvider } from "@/components/theme-provider";
import { tools } from "@/test/fixtures";
import { server } from "@/test/server";

function recordRequests() {
  const urls: string[] = [];
  const listener = ({ request }: { request: Request }) => {
    urls.push(new URL(request.url).pathname);
  };
  server.events.on("request:start", listener);
  return {
    urls,
    stop: () => server.events.removeListener("request:start", listener),
  };
}

function renderWithRouter(path: string) {
  const queryClient = new QueryClient();
  const router = createAppRouter(queryClient, path);
  render(
    <ThemeProvider>
      <QueryClientProvider client={queryClient}>
        <RouterProvider router={router} />
      </QueryClientProvider>
    </ThemeProvider>,
  );
  return router;
}

function View({ search, onSearchChange }: TabViewProps) {
  return (
    <DataTable
      columns={[{ accessorKey: "name", header: "Name" }]}
      data={[]}
      isLoading={false}
      search={search}
      onSearchChange={onSearchChange}
      globalFilterPlaceholder="Filter"
    />
  );
}

const original = { ...tabViews };
afterEach(() => Object.assign(tabViews, original));

it("renders unsupported state without fetching", async () => {
  const rec = recordRequests();
  render(<App initialPath="/tools/pi/marketplaces" />);
  expect(
    await screen.findByText("Pi doesn't support marketplaces."),
  ).toBeTruthy();
  rec.stop();
  expect(rec.urls).toContain("/api/v1/tools");
  expect(rec.urls).not.toContain("/api/v1/tools/pi/marketplaces");
});

it("undetected tool shows not-found copy", async () => {
  server.use(
    http.get("/api/v1/tools", () =>
      HttpResponse.json(
        tools.map((t) =>
          t.id === "codex"
            ? { ...t, detected: false, configDir: "/Users/x/.codex" }
            : t,
        ),
      ),
    ),
  );
  const rec = recordRequests();
  const user = userEvent.setup();
  render(<App initialPath="/tools/codex/plugins" />);
  expect(
    await screen.findByText("Codex not found at /Users/x/.codex."),
  ).toBeTruthy();
  await user.click(screen.getByRole("tab", { name: "Skills" }));
  await waitFor(() =>
    expect(screen.getByRole("tab", { name: "Skills" }).dataset.state).toBe(
      "active",
    ),
  );
  expect(screen.getByText("Codex not found at /Users/x/.codex.")).toBeTruthy();
  rec.stop();
  expect(rec.urls.filter((u) => u.startsWith("/api/v1/tools/"))).toEqual([]);
});

it("tab switch updates the URL", async () => {
  const user = userEvent.setup();
  const router = renderWithRouter("/tools/claude-code/plugins?q=abc");
  await user.click(await screen.findByRole("tab", { name: "Skills" }));
  await waitFor(() =>
    expect(router.state.location.pathname).toBe("/tools/claude-code/skills"),
  );
  expect(router.state.location.search).toEqual({});
  expect(screen.getByRole("tab", { name: "Skills" }).dataset.state).toBe(
    "active",
  );
});

it("overview shows counts per detected tool", async () => {
  server.use(
    http.get("/api/v1/tools/:tool/plugins", () =>
      HttpResponse.json([{ name: "a" }, { name: "b" }, { name: "c" }]),
    ),
    http.get("/api/v1/tools/:tool/skills", () =>
      HttpResponse.json([{ name: "s" }]),
    ),
    http.get("/api/v1/updates", () =>
      HttpResponse.json({
        stale: false,
        items: [
          { tool: "pi", state: "available" },
          { tool: "pi", state: "available" },
          { tool: "codex", state: "up-to-date" },
        ],
      }),
    ),
  );
  render(<App initialPath="/" />);
  const main = await screen.findByRole("main");
  const card = (await within(main).findByRole("link", { name: "Pi" })).closest(
    "[data-slot=card]",
  ) as HTMLElement;
  const row = (label: string) =>
    within(card).getByText(label).parentElement as HTMLElement;
  await waitFor(() => expect(row("plugins").textContent).toBe("plugins3"));
  expect(row("skills").textContent).toBe("skills1");
  expect(row("MCP servers").textContent).toBe("MCP servers0");
  expect(row("updates available").textContent).toBe("updates available2");
});

it("typing in the filter keeps every character in input and URL", async () => {
  tabViews.plugins = View;
  const user = userEvent.setup();
  const router = renderWithRouter("/tools/claude-code/plugins");
  const input = await screen.findByLabelText("Filter");
  await user.type(input, "abc");
  expect((input as HTMLInputElement).value).toBe("abc");
  await waitFor(() =>
    expect(router.state.location.search).toEqual({ q: "abc" }),
  );
  expect(router.history.length).toBe(1);
});

it("check updates posts the tool id and shows errors", async () => {
  let body: unknown;
  server.use(
    http.post("/api/v1/updates/check", async ({ request }) => {
      body = await request.json();
      return HttpResponse.json({ stale: false, items: [] });
    }),
  );
  const user = userEvent.setup();
  render(<App initialPath="/tools/pi/plugins" />);
  await user.click(
    await screen.findByRole("button", { name: "Check updates" }),
  );
  await waitFor(() => expect(body).toEqual({ tools: ["pi"] }));
  expect(await screen.findByText(/Checked Pi/)).toBeTruthy();

  server.use(
    http.post("/api/v1/updates/check", () =>
      HttpResponse.json(
        { title: "Bad", status: 502, detail: "boom" },
        { status: 502 },
      ),
    ),
  );
  await user.click(screen.getByRole("button", { name: "Check updates" }));
  expect(await screen.findByText(/boom|Bad/)).toBeTruthy();
});
