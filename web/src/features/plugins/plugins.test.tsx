import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { expect, it } from "vitest";
import { renderTab } from "@/test/render";
import { server } from "@/test/server";
import { PluginsTable } from "./plugins-table";

const plugin = (over: Record<string, unknown>) => ({
  id: "foo@m",
  name: "foo",
  marketplace: "m",
  version: "1.0.0",
  commitSha: "abc",
  source: "m",
  enabled: false,
  scope: "user",
  readOnly: false,
  ...over,
});

const ok = { commands: [], output: "", file: "", restartHint: false };

function usePlugins(items: unknown[], updates: unknown[] = []) {
  server.use(
    http.get("/api/v1/tools/:tool/plugins", () => HttpResponse.json(items)),
    http.get("/api/v1/updates", () =>
      HttpResponse.json({ stale: false, items: updates }),
    ),
  );
}

const status = (over: Record<string, unknown>) => ({
  tool: "claude-code",
  kind: "plugin",
  ref: "foo@m",
  current: "1.0.0",
  latest: "1.1.0",
  state: "available",
  ...over,
});

async function openActions(
  user: ReturnType<typeof userEvent.setup>,
  name: string,
) {
  const row = (await screen.findByText(name)).closest("tr") as HTMLElement;
  await user.click(
    within(row).getByRole("button", { name: `Actions for ${name}` }),
  );
}

it("plugin enable switch confirms with exact command", async () => {
  usePlugins([plugin({})]);
  let enabled = 0;
  server.use(
    http.post("/api/v1/tools/claude-code/plugins/foo%40m/enable", () => {
      enabled++;
      return HttpResponse.json(ok);
    }),
  );
  const user = userEvent.setup();
  renderTab(PluginsTable, "claude-code");
  const sw = await screen.findByRole("switch", { name: "Enable foo" });
  await user.click(sw);
  expect(
    await screen.findByText("claude plugin enable --scope user -- foo@m"),
  ).toBeTruthy();
  // Not optimistic: the switch has not flipped while the dialog is open.
  expect(sw.getAttribute("aria-checked")).toBe("false");
  await user.click(screen.getByRole("button", { name: "Enable" }));
  await waitFor(() => expect(enabled).toBe(1));
});

it("an enabled plugin's switch confirms disable", async () => {
  usePlugins([plugin({ enabled: true })]);
  const user = userEvent.setup();
  renderTab(PluginsTable, "claude-code");
  await user.click(await screen.findByRole("switch", { name: "Disable foo" }));
  expect(
    await screen.findByText("claude plugin disable --scope user -- foo@m"),
  ).toBeTruthy();
});

it("no switch when enabled is undefined or the tool cannot enable", async () => {
  usePlugins([plugin({ enabled: undefined })]);
  renderTab(PluginsTable, "claude-code");
  await screen.findByText("foo");
  expect(screen.queryByRole("switch")).toBeNull();
});

it("no switch for a tool without enable/disable", async () => {
  usePlugins([plugin({ enabled: true })]);
  renderTab(PluginsTable, "opencode");
  await screen.findByText("foo");
  expect(screen.queryByRole("switch")).toBeNull();
});

it("update action only when update available", async () => {
  usePlugins(
    [plugin({}), plugin({ id: "bar@m", name: "bar" })],
    [
      status({}),
      status({ ref: "bar@m", state: "up-to-date" }),
      status({ ref: "baz@m", tool: "codex" }),
    ],
  );
  const user = userEvent.setup();
  renderTab(PluginsTable, "claude-code");
  await openActions(user, "foo");
  expect(await screen.findByRole("menuitem", { name: "Update" })).toBeTruthy();
  await user.keyboard("{Escape}");
  await waitFor(() => expect(screen.queryByRole("menuitem")).toBeNull());
  await openActions(user, "bar");
  expect(
    await screen.findByRole("menuitem", { name: "Uninstall" }),
  ).toBeTruthy();
  expect(screen.queryByRole("menuitem", { name: "Update" })).toBeNull();
});

it("update from another tool or kind does not count", async () => {
  usePlugins(
    [plugin({})],
    [status({ tool: "codex" }), status({ kind: "marketplace" })],
  );
  const user = userEvent.setup();
  renderTab(PluginsTable, "claude-code");
  await openActions(user, "foo");
  await screen.findByRole("menuitem", { name: "Uninstall" });
  expect(screen.queryByRole("menuitem", { name: "Update" })).toBeNull();
});

it("read-only plugins have no uninstall", async () => {
  usePlugins([plugin({ readOnly: true })]);
  renderTab(PluginsTable, "claude-code");
  await screen.findByText("foo");
  // No applicable action: no menu at all.
  expect(screen.queryByRole("button", { name: "Actions for foo" })).toBeNull();
});

it("uninstall confirms with exact command", async () => {
  usePlugins([plugin({})]);
  let removed = 0;
  server.use(
    http.delete("/api/v1/tools/claude-code/plugins/foo%40m", () => {
      removed++;
      return HttpResponse.json(ok);
    }),
  );
  const user = userEvent.setup();
  renderTab(PluginsTable, "claude-code");
  await openActions(user, "foo");
  await user.click(await screen.findByRole("menuitem", { name: "Uninstall" }));
  expect(
    await screen.findByText("claude plugin uninstall --scope user -- foo@m"),
  ).toBeTruthy();
  await user.click(screen.getByRole("button", { name: "Uninstall" }));
  await waitFor(() => expect(removed).toBe(1));
});

it("updates-only facet keeps plugins with an available update", async () => {
  usePlugins([plugin({}), plugin({ id: "bar@m", name: "bar" })], [status({})]);
  const user = userEvent.setup();
  renderTab(PluginsTable, "claude-code");
  await screen.findByText("bar");
  await user.click(screen.getByRole("button", { name: "Updates" }));
  await user.click(
    await screen.findByRole("menuitemradio", { name: "Updates only" }),
  );
  await waitFor(() => expect(screen.queryByText("bar")).toBeNull());
  expect(screen.getByText("foo")).toBeTruthy();
});

const catalog = [
  {
    name: "a",
    marketplace: "m",
    description: "Alpha tool",
    version: "1",
    category: "x",
    installed: false,
  },
  {
    name: "b",
    marketplace: "m",
    description: "Beta tool",
    version: "1",
    category: "x",
    installed: true,
  },
  {
    name: "c",
    marketplace: "n",
    description: "Gamma tool",
    version: "1",
    category: "x",
    installed: false,
  },
];

it("install dialog lists only uninstalled catalog entries", async () => {
  usePlugins([]);
  server.use(
    http.get("/api/v1/tools/claude-code/plugins/catalog", () =>
      HttpResponse.json(catalog),
    ),
  );
  const user = userEvent.setup();
  renderTab(PluginsTable, "claude-code");
  await user.click(await screen.findByRole("button", { name: "Install" }));
  const dialog = await screen.findByRole("dialog");
  expect(await within(dialog).findByText("Alpha tool")).toBeTruthy();
  expect(within(dialog).getByText("Gamma tool")).toBeTruthy();
  expect(within(dialog).queryByText("Beta tool")).toBeNull();
  await user.type(
    within(dialog).getByRole("searchbox", { name: "Search catalog" }),
    "gamma",
  );
  await waitFor(() =>
    expect(within(dialog).queryByText("Alpha tool")).toBeNull(),
  );
  expect(within(dialog).getByText("Gamma tool")).toBeTruthy();
});

it("choosing a catalog entry confirms install of name@marketplace", async () => {
  usePlugins([]);
  const bodies: unknown[] = [];
  server.use(
    http.get("/api/v1/tools/claude-code/plugins/catalog", () =>
      HttpResponse.json(catalog),
    ),
    http.post("/api/v1/tools/claude-code/plugins", async ({ request }) => {
      bodies.push(await request.json());
      return HttpResponse.json(ok);
    }),
  );
  const user = userEvent.setup();
  renderTab(PluginsTable, "claude-code");
  await user.click(await screen.findByRole("button", { name: "Install" }));
  await user.click(
    await screen.findByRole("button", { name: /^c\b.*Gamma tool/ }),
  );
  expect(
    await screen.findByText("claude plugin install --scope user -- c@n"),
  ).toBeTruthy();
  await user.click(screen.getByRole("button", { name: "Install c" }));
  await waitFor(() => expect(bodies).toEqual([{ id: "c@n" }]));
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  expect(screen.queryByRole("alertdialog")).toBeNull();
});
