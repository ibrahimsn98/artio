import {
  QueryClient,
  QueryClientProvider,
  useQuery,
} from "@tanstack/react-query";
import { RouterProvider } from "@tanstack/react-router";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { afterEach, expect, it } from "vitest";
import { resourceQuery } from "@/api/queries";
import { App, createAppRouter } from "@/app";
import { DataTable } from "@/components/data-table";
import { type TabViewProps, tabViews } from "@/components/tab-views";
import { ThemeProvider } from "@/components/theme-provider";
import { Toaster } from "@/components/ui/sonner";
import type { Tab } from "@/lib/capabilities";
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
        <Toaster />
      </QueryClientProvider>
    </ThemeProvider>,
  );
  return { router, queryClient };
}

// Real fetching views, injected through the tabViews seam (a module-level
// override restored in afterEach). If a gate let one render, it would request.
function Fetching({ tool, kind }: { tool: TabViewProps["tool"]; kind: Tab }) {
  useQuery(resourceQuery(tool.id, kind));
  return <p>fetching view</p>;
}
function useFetchingViews() {
  tabViews.marketplaces = ({ tool }) => (
    <Fetching tool={tool} kind="marketplaces" />
  );
  tabViews.plugins = ({ tool }) => <Fetching tool={tool} kind="plugins" />;
  tabViews.skills = ({ tool }) => <Fetching tool={tool} kind="skills" />;
  tabViews.mcp = ({ tool }) => <Fetching tool={tool} kind="mcp" />;
}
const settle = () => new Promise((r) => setTimeout(r, 100));

function View({ search, onSearchChange }: TabViewProps) {
  return (
    <DataTable
      columns={[{ accessorKey: "name", header: "Name" }]}
      data={[{ name: "row" }]}
      isLoading={false}
      search={search}
      onSearchChange={onSearchChange}
      noun="thing"
    />
  );
}

const original = { ...tabViews };
afterEach(() => Object.assign(tabViews, original));

it("renders unsupported state without fetching", async () => {
  useFetchingViews();
  const rec = recordRequests();
  render(<App initialPath="/tools/pi/marketplaces" />);
  expect(
    await screen.findByText("Pi doesn't support marketplaces."),
  ).toBeTruthy();
  const instead = screen.getByRole("link", { name: "Go to plugins" });
  expect(instead.getAttribute("href")).toBe("/tools/pi/plugins");
  await settle();
  rec.stop();
  expect(screen.queryByText("fetching view")).toBeNull();
  expect(rec.urls).toContain("/api/v1/tools");
  expect(rec.urls).not.toContain("/api/v1/tools/pi/marketplaces");
});

it("fetching view does fetch on a supported tab (control)", async () => {
  useFetchingViews();
  const rec = recordRequests();
  render(<App initialPath="/tools/claude-code/plugins" />);
  expect(await screen.findByText("fetching view")).toBeTruthy();
  await waitFor(() =>
    expect(rec.urls).toContain("/api/v1/tools/claude-code/plugins"),
  );
  rec.stop();
});

it("tool header shows the config dir with ~ and the full path as its title", async () => {
  render(<App initialPath="/tools/codex/plugins" />);
  const main = await screen.findByRole("main");
  const dir = await within(main).findByText("~/.codex · 0.0.0-e2e");
  expect(dir.getAttribute("title")).toBe("$HOME/.codex");
});

it("undetected tool shows not-found copy", async () => {
  server.use(
    http.get("/api/v1/tools", () =>
      HttpResponse.json(
        tools.map((t) =>
          t.id === "codex"
            ? {
                ...t,
                detected: false,
                configDir: "/Users/x/.codex",
                displayDir: "~/.codex",
              }
            : t,
        ),
      ),
    ),
  );
  useFetchingViews();
  const rec = recordRequests();
  const user = userEvent.setup();
  render(<App initialPath="/tools/codex/plugins" />);
  const notFound = await screen.findByText("Codex not found at ~/.codex.");
  // The full path stays one hover away.
  expect(notFound.getAttribute("title")).toBe("/Users/x/.codex");
  const fix = screen.getByRole("link", { name: "Change its folder" });
  expect(fix.getAttribute("href")).toBe("/settings");
  await user.click(screen.getByRole("tab", { name: "Skills" }));
  await waitFor(() =>
    expect(screen.getByRole("tab", { name: "Skills" }).dataset.state).toBe(
      "active",
    ),
  );
  expect(screen.getByText("Codex not found at ~/.codex.")).toBeTruthy();
  await settle();
  rec.stop();
  expect(screen.queryByText("fetching view")).toBeNull();
  expect(rec.urls.filter((u) => u.startsWith("/api/v1/tools/"))).toEqual([]);
  const check = screen.getByRole("button", { name: "Check updates" });
  expect((check as HTMLButtonElement).disabled).toBe(true);
});

it("tab switch updates the URL", async () => {
  const user = userEvent.setup();
  const { router } = renderWithRouter("/tools/claude-code/plugins?q=abc");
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
  const { router } = renderWithRouter("/tools/claude-code/plugins");
  const input = await screen.findByLabelText("Filter things");
  await user.type(input, "abc");
  expect((input as HTMLInputElement).value).toBe("abc");
  await waitFor(() =>
    expect(router.state.location.search).toEqual({ q: "abc" }),
  );
  expect(router.history.length).toBe(1);
});

it("overview fetches only supported kinds and nothing for undetected tools", async () => {
  server.use(
    http.get("/api/v1/tools", () =>
      HttpResponse.json(
        tools.map((t) => {
          if (t.id === "codex") {
            return {
              ...t,
              detected: false,
              configDir: "/Users/x/.codex",
              displayDir: "~/.codex",
            };
          }
          if (t.id === "opencode") {
            return {
              ...t,
              capabilities: t.capabilities.map((c) =>
                c.kind === "skill" ? { ...c, supported: false } : c,
              ),
            };
          }
          return t;
        }),
      ),
    ),
  );
  const rec = recordRequests();
  render(<App initialPath="/" />);
  const main = await screen.findByRole("main");
  expect(
    await within(main).findByText("Codex not found at ~/.codex."),
  ).toBeTruthy();
  await waitFor(() =>
    expect(rec.urls).toContain("/api/v1/tools/opencode/mcp-servers"),
  );
  await settle();
  rec.stop();
  const toolReqs = rec.urls.filter((u) => u.startsWith("/api/v1/tools/"));
  expect(toolReqs.filter((u) => u.startsWith("/api/v1/tools/codex"))).toEqual(
    [],
  );
  expect(toolReqs).not.toContain("/api/v1/tools/opencode/skills");
  expect(toolReqs).toContain("/api/v1/tools/opencode/plugins");
  expect(toolReqs).toContain("/api/v1/tools/pi/skills");
  expect(toolReqs.some((u) => u.endsWith("/marketplaces"))).toBe(false);
});

it("shows Unknown tool and Unknown tab", async () => {
  const first = render(<App initialPath="/tools/nope/plugins" />);
  expect(await screen.findByText("Unknown tool")).toBeTruthy();
  first.unmount();
  render(<App initialPath="/tools/pi/nope" />);
  expect(await screen.findByText("Unknown tab")).toBeTruthy();
});

it("sidebar marks the current page active", async () => {
  render(<App initialPath="/tools/pi/plugins" />);
  const nav = await screen.findByRole("navigation");
  const pi = await within(nav).findByRole("link", { name: "Pi" });
  expect(pi.getAttribute("data-active")).toBe("true");
  expect(
    within(nav)
      .getByRole("link", { name: "Claude Code" })
      .getAttribute("data-active"),
  ).toBe("false");
  expect(
    within(nav)
      .getByRole("link", { name: /Overview/ })
      .getAttribute("data-active"),
  ).toBe("false");
});

it("sidebar marks Overview active on the overview page", async () => {
  render(<App initialPath="/" />);
  const nav = await screen.findByRole("navigation");
  const overview = await within(nav).findByRole("link", { name: /Overview/ });
  expect(overview.getAttribute("data-active")).toBe("true");
});

const errorToasts = () =>
  Array.from(
    document.querySelectorAll('[data-sonner-toast][data-type="error"]'),
  );

it("check updates is disabled while pending and sets the updates cache", async () => {
  let body: unknown;
  let release: () => void = () => {};
  const gate = new Promise<void>((r) => {
    release = r;
  });
  const report = {
    stale: false,
    items: [
      {
        tool: "pi",
        kind: "plugin",
        ref: "x",
        current: "1",
        latest: "2",
        state: "available",
      },
      // The report covers every tool; the toast counts Pi's only.
      {
        tool: "claude-code",
        kind: "plugin",
        ref: "y",
        current: "1",
        latest: "2",
        state: "available",
      },
    ],
  };
  server.use(
    http.post("/api/v1/updates/check", async ({ request }) => {
      body = await request.json();
      await gate;
      return HttpResponse.json(report);
    }),
  );
  const user = userEvent.setup();
  const { queryClient } = renderWithRouter("/tools/pi/plugins");
  await user.click(
    await screen.findByRole("button", { name: "Check updates" }),
  );
  const pending = await screen.findByRole("button", { name: "Checking..." });
  expect((pending as HTMLButtonElement).disabled).toBe(true);
  release();
  await waitFor(() =>
    expect(
      (
        screen.getByRole("button", {
          name: "Check updates",
        }) as HTMLButtonElement
      ).disabled,
    ).toBe(false),
  );
  expect(body).toEqual({ tools: ["pi"] });
  expect(queryClient.getQueryData(["updates"])).toEqual(report);
  expect(await screen.findByText("1 update available for Pi.")).toBeTruthy();
});

it("a tool's check says what it could not check and links to the reasons", async () => {
  const at = "2026-12-16T10:00:00Z";
  const unknown = (tool: string, ref: string) => ({
    tool,
    kind: "plugin",
    ref,
    current: "1",
    latest: "",
    state: "unknown",
    error: `no version for ${ref}`,
    checkedAt: at,
  });
  const report = {
    stale: false,
    checkedAt: at,
    items: [
      unknown("pi", "mine"),
      { ...unknown("pi", "fine"), state: "up-to-date", error: undefined },
      // Checked later: its time is not Pi's.
      { ...unknown("codex", "other"), checkedAt: "2026-12-16T11:00:00Z" },
    ],
  };
  let checked = false;
  server.use(
    http.get("/api/v1/updates", () =>
      HttpResponse.json(checked ? report : { stale: false, items: [] }),
    ),
    http.post("/api/v1/updates/check", () => {
      checked = true;
      return HttpResponse.json(report);
    }),
  );
  const user = userEvent.setup();
  const { router } = renderWithRouter("/tools/pi/plugins");
  const button = await screen.findByRole("button", { name: "Check updates" });
  expect(screen.queryByText(/^Checked/)).toBeNull();
  await user.click(button);

  const text = "No updates found for Pi. Couldn't check 1 of 2 items.";
  const toast = (await screen.findByText(text)).closest(
    "[data-sonner-toast]",
  ) as HTMLElement;
  expect(toast.getAttribute("data-type")).toBe("warning");
  expect(screen.getByTitle(new Date(at).toLocaleString())).toBeTruthy();

  await user.click(within(toast).getByRole("button", { name: "Show details" }));
  expect(await screen.findByText("no version for mine")).toBeTruthy();
  expect(router.state.location.pathname).toBe("/updates");
  expect(screen.queryByText("no version for other")).toBeNull();
  // Problems come before what is up to date.
  const refs = screen
    .getAllByRole("row")
    .map((r) => r.textContent ?? "")
    .filter((t) => /mine|fine/.test(t));
  expect(refs).toHaveLength(2);
  expect(refs[0]).toContain("mine");
});

it("check updates shows the message for ApiError and non-ApiError failures", async () => {
  const user = userEvent.setup();
  render(<App initialPath="/tools/pi/plugins" />);
  server.use(
    http.post("/api/v1/updates/check", () =>
      HttpResponse.json(
        { title: "Bad", status: 502, detail: "boom" },
        { status: 502 },
      ),
    ),
  );
  await user.click(
    await screen.findByRole("button", { name: "Check updates" }),
  );
  await waitFor(() => expect(errorToasts()).toHaveLength(1));
  expect(errorToasts()[0]?.textContent).toContain("boom");

  server.use(http.post("/api/v1/updates/check", () => HttpResponse.error()));
  await user.click(screen.getByRole("button", { name: "Check updates" }));
  await waitFor(() => expect(errorToasts()).toHaveLength(2));
  const text = errorToasts()[0]?.textContent ?? "";
  expect(text.length).toBeGreaterThan(0);
  expect(text).not.toContain("boom");
});

it("keeps working when the internet connection drops", async () => {
  server.use(
    http.get("/api/v1/tools/:tool/plugins", () =>
      HttpResponse.json([{ id: "kit@m", name: "kit", marketplace: "m" }]),
    ),
  );
  const user = userEvent.setup();
  render(<App initialPath="/settings" />);
  const nav = await screen.findByRole("navigation");
  const codex = await within(nav).findByRole("link", { name: "Codex" });
  window.dispatchEvent(new Event("offline"));
  try {
    await user.click(codex);
    expect(await screen.findByText("kit")).toBeTruthy();
  } finally {
    window.dispatchEvent(new Event("online"));
  }
});

it("tabs show how much is in them, and only what the tool has", async () => {
  server.use(
    http.get("/api/v1/tools/pi/plugins", () =>
      HttpResponse.json([{ name: "a" }, { name: "b" }]),
    ),
    http.get("/api/v1/tools/pi/skills", () =>
      HttpResponse.json([{ name: "s" }]),
    ),
  );
  render(<App initialPath="/tools/pi/plugins" />);
  const plugins = await screen.findByRole("tab", { name: "Plugins" });
  await waitFor(() => expect(plugins.textContent).toBe("Plugins2"));
  expect(screen.getByRole("tab", { name: "Skills" }).textContent).toBe(
    "Skills1",
  );
  expect(screen.queryByRole("tab", { name: "Marketplaces" })).toBeNull();
  // Its content can be reached by keyboard, so it is no stop of its own.
  expect(screen.getByRole("tabpanel").tabIndex).toBe(-1);
});

it("a tab the tool lacks stays in view when its address is opened", async () => {
  render(<App initialPath="/tools/pi/marketplaces" />);
  const tab = await screen.findByRole("tab", { name: "Marketplaces" });
  expect(tab.dataset.state).toBe("active");
});

it("a running Update all stays in view when the page behind it changes", async () => {
  const update = (ref: string) => ({
    tool: "claude-code",
    kind: "plugin",
    ref,
    current: "1",
    latest: "2",
    state: "available",
  });
  server.use(
    http.get("/api/v1/updates", () =>
      HttpResponse.json({ stale: false, items: [update("a"), update("b")] }),
    ),
    http.post(
      "/api/v1/tools/claude-code/plugins/:id/update",
      () => new Promise<never>(() => {}),
    ),
  );
  const user = userEvent.setup();
  const { router } = renderWithRouter("/updates");
  await user.click(await screen.findByRole("button", { name: "Update all" }));
  await user.click(
    await screen.findByRole("button", { name: "Update 2 items" }),
  );
  // As the browser's Back button does.
  await router.navigate({ to: "/settings" });
  expect(router.state.location.pathname).toBe("/settings");
  expect(await screen.findByText("Updating 1 of 2: a")).toBeTruthy();
});

it("a tool's page updates everything of that tool at once", async () => {
  const update = (tool: string, ref: string) => ({
    tool,
    kind: "plugin",
    ref,
    current: "1",
    latest: "2",
    state: "available",
  });
  server.use(
    http.get("/api/v1/updates", () =>
      HttpResponse.json({
        stale: false,
        items: [update("omp", "a@m"), update("omp", "b@m"), update("pi", "c")],
      }),
    ),
  );
  const user = userEvent.setup();
  const { router } = renderWithRouter("/tools/omp/skills");
  await user.click(await screen.findByRole("button", { name: "Update all" }));
  const dialog = await screen.findByRole("alertdialog");
  expect(within(dialog).getAllByRole("listitem")).toHaveLength(2);
  await user.click(within(dialog).getByRole("button", { name: "Cancel" }));
  // Pi has one update only.
  await router.navigate({
    to: "/tools/$toolId/$tab",
    params: { toolId: "pi", tab: "plugins" },
  });
  expect(await screen.findByRole("heading", { name: "Pi" })).toBeTruthy();
  expect(screen.queryByRole("button", { name: "Update all" })).toBeNull();
});
