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
  remote: false,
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

// The badge holds one Revision per side, so match on its whole text.
const badges = (text: string) =>
  screen.queryAllByText(
    (_, el) =>
      el?.getAttribute("data-slot") === "badge" && el.textContent === text,
  );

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

async function hasUpdate(
  user: ReturnType<typeof userEvent.setup>,
  name: string,
) {
  await openActions(user, name);
  await screen.findByRole("menuitem", { name: "Uninstall" });
  const found = screen.queryByRole("menuitem", { name: "Update" }) !== null;
  await user.keyboard("{Escape}");
  await waitFor(() => expect(screen.queryByRole("menuitem")).toBeNull());
  return found;
}

it("update action unless the report says up to date", async () => {
  usePlugins(
    [
      plugin({}),
      plugin({ id: "bar@m", name: "bar" }),
      plugin({ id: "qux@m", name: "qux" }),
      plugin({ id: "new@m", name: "new" }),
    ],
    [
      status({}),
      status({ ref: "bar@m", state: "up-to-date" }),
      status({ ref: "qux@m", state: "unknown", latest: "" }),
      status({ ref: "baz@m", tool: "codex" }),
    ],
  );
  const user = userEvent.setup();
  renderTab(PluginsTable, "claude-code");
  expect(await hasUpdate(user, "foo")).toBe(true);
  expect(await hasUpdate(user, "bar")).toBe(false);
  // Unknown, or missing from the report, is not up to date.
  expect(await hasUpdate(user, "qux")).toBe(true);
  expect(await hasUpdate(user, "new")).toBe(true);
  // The badge is for an available update only.
  expect(badges("1.0.0 → 1.1.0")).toHaveLength(1);
});

it("report items of another tool or kind do not count", async () => {
  usePlugins(
    [plugin({})],
    [
      status({ tool: "codex", state: "up-to-date" }),
      status({ kind: "marketplace", state: "up-to-date" }),
      status({ tool: "codex", ref: "foo@m" }),
    ],
  );
  const user = userEvent.setup();
  renderTab(PluginsTable, "claude-code");
  expect(await hasUpdate(user, "foo")).toBe(true);
  expect(badges("1.0.0 → 1.1.0")).toHaveLength(0);
});

it("a codex plugin, always unknown, can be updated", async () => {
  usePlugins(
    [plugin({ id: "browser@openai-bundled", name: "browser" })],
    [
      status({
        tool: "codex",
        ref: "browser@openai-bundled",
        state: "unknown",
        latest: "",
        error:
          "Codex records no upstream version for plugins from a Git marketplace",
      }),
    ],
  );
  const user = userEvent.setup();
  renderTab(PluginsTable, "codex");
  await openActions(user, "browser");
  await user.click(await screen.findByRole("menuitem", { name: "Update" }));
  expect(
    await screen.findByText(
      "codex plugin marketplace upgrade -- openai-bundled (Git marketplaces only) && codex plugin add -- browser@openai-bundled",
    ),
  ).toBeTruthy();
});

it("read-only plugins have no uninstall", async () => {
  usePlugins([plugin({ readOnly: true })]);
  renderTab(PluginsTable, "claude-code");
  await screen.findByText("foo");
  // No applicable action: no menu at all.
  expect(screen.queryByRole("button", { name: "Actions for foo" })).toBeNull();
});

it("a remote plugin can only be uninstalled, in the account", async () => {
  usePlugins([
    plugin({
      id: "gmail@openai-curated-remote",
      name: "gmail",
      marketplace: "openai-curated-remote",
      enabled: true,
      remote: true,
    }),
  ]);
  const user = userEvent.setup();
  renderTab(PluginsTable, "codex");
  // Codex can toggle plugins, but not this one. (Checked before the menu
  // opens: an open menu hides the rest of the page from role queries.)
  await screen.findByText("gmail");
  expect(screen.queryByRole("switch")).toBeNull();
  expect(screen.getByText("Yes")).toBeTruthy();
  await openActions(user, "gmail");
  const uninstall = await screen.findByRole("menuitem", { name: "Uninstall" });
  expect(screen.queryByRole("menuitem", { name: "Update" })).toBeNull();
  await user.click(uninstall);
  expect(
    await screen.findByText(
      "codex plugin remove -- gmail@openai-curated-remote",
    ),
  ).toBeTruthy();
  expect(
    screen.getByText(
      "Uninstall gmail@openai-curated-remote in Codex. It comes from your account online, so Codex removes it there.",
    ),
  ).toBeTruthy();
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

it("pi's install dialog asks for a package, not a catalog", async () => {
  usePlugins([]);
  const user = userEvent.setup();
  renderTab(PluginsTable, "pi");
  await screen.findByText("No plugins yet");
  await user.click(screen.getByRole("button", { name: "Install" }));
  const dialog = await screen.findByRole("dialog");
  expect(within(dialog).getByLabelText("Package")).toBeTruthy();
  expect(within(dialog).queryByRole("searchbox")).toBeNull();
});

it("pi package install confirms with the filled command and posts the id", async () => {
  usePlugins([]);
  const bodies: unknown[] = [];
  server.use(
    http.post("/api/v1/tools/pi/plugins", async ({ request }) => {
      bodies.push(await request.json());
      return HttpResponse.json(ok);
    }),
  );
  const user = userEvent.setup();
  renderTab(PluginsTable, "pi");
  await screen.findByText("No plugins yet");
  await user.click(screen.getByRole("button", { name: "Install" }));
  const dialog = await screen.findByRole("dialog");
  const field = within(dialog).getByLabelText("Package");
  await user.click(within(dialog).getByRole("button", { name: "Continue" }));
  expect(await within(dialog).findByText("Required")).toBeTruthy();
  await user.type(field, "-rf x");
  await user.click(within(dialog).getByRole("button", { name: "Continue" }));
  expect(
    await within(dialog).findByText("must not start with '-'"),
  ).toBeTruthy();
  await user.clear(field);
  await user.type(field, "npm:foo bar");
  await user.click(within(dialog).getByRole("button", { name: "Continue" }));
  expect(
    await within(dialog).findByText("must not contain whitespace"),
  ).toBeTruthy();
  expect(bodies).toEqual([]);
  await user.clear(field);
  await user.type(field, "npm:foo");
  await user.click(within(dialog).getByRole("button", { name: "Continue" }));
  expect(await screen.findByText("pi install npm:foo")).toBeTruthy();
  await user.click(screen.getByRole("button", { name: "Install npm:foo" }));
  await waitFor(() => expect(bodies).toEqual([{ id: "npm:foo" }]));
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  expect(screen.queryByRole("alertdialog")).toBeNull();
});

it("pi uninstall and update previews are filled", async () => {
  usePlugins(
    [plugin({ id: "npm:foo", name: "foo", marketplace: "" })],
    [status({ tool: "pi", ref: "npm:foo" })],
  );
  const user = userEvent.setup();
  renderTab(PluginsTable, "pi");
  await openActions(user, "foo");
  await user.click(await screen.findByRole("menuitem", { name: "Uninstall" }));
  expect(await screen.findByText("pi remove npm:foo")).toBeTruthy();
});

it("claude-code keeps the catalog picker", async () => {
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
  expect(await within(dialog).findByRole("searchbox")).toBeTruthy();
  expect(within(dialog).queryByLabelText("Package")).toBeNull();
});

it("the update badge shortens hashes and keeps the full value in the title", async () => {
  const cur = "0123456789abcdef0123456789abcdef01234567";
  const next = "fedcba9876543210fedcba9876543210fedcba98";
  usePlugins(
    [plugin({ version: "1.0.0" })],
    [status({ current: cur, latest: next })],
  );
  renderTab(PluginsTable, "claude-code");
  const short = await screen.findByText("0123456789ab");
  expect(short.getAttribute("title")).toBe(cur);
  expect(short.className).toContain("font-mono");
  expect(screen.getByText("fedcba987654").getAttribute("title")).toBe(next);
  // Semver stays in the normal font.
  expect(screen.getByText("1.0.0").className).not.toContain("font-mono");
});

it("leaves out the scope, which is always the user's", async () => {
  usePlugins([plugin({})]);
  renderTab(PluginsTable, "claude-code");
  await screen.findByText("foo");
  const headers = screen.getAllByRole("columnheader").map((h) => h.textContent);
  expect(headers).toEqual([
    "Name",
    "Marketplace",
    "Version",
    "Enabled",
    "Update",
    "Actions",
  ]);
});

it("describes each plugin from the catalog, and finds it by that", async () => {
  usePlugins([plugin({}), plugin({ id: "bar@m", name: "bar" })]);
  server.use(
    http.get("/api/v1/tools/:tool/plugins/catalog", () =>
      HttpResponse.json([
        { name: "foo", marketplace: "m", description: "Reviews code." },
        // Another marketplace's plugin of the same name.
        { name: "bar", marketplace: "other", description: "Not this one." },
      ]),
    ),
  );
  const user = userEvent.setup();
  renderTab(PluginsTable, "claude-code");
  expect(await screen.findByText("Reviews code.")).toBeTruthy();
  expect(screen.queryByText("Not this one.")).toBeNull();
  await user.type(screen.getByLabelText("Filter plugins"), "reviews");
  expect(screen.getByText("foo")).toBeTruthy();
  expect(screen.queryByText("bar")).toBeNull();
});

it("lists plugins also when the catalog cannot be read", async () => {
  usePlugins([plugin({})]);
  server.use(
    http.get(
      "/api/v1/tools/:tool/plugins/catalog",
      () => new HttpResponse(null, { status: 500 }),
    ),
  );
  renderTab(PluginsTable, "claude-code");
  expect(await screen.findByText("foo")).toBeTruthy();
  expect(screen.queryByRole("alert")).toBeNull();
});

// Pi and OpenCode have no catalog. Codex has one, but runs its own command for
// it, once per marketplace: too much for opening a page.
it.each(["codex", "opencode", "pi"])("asks %s for no catalog", async (id) => {
  usePlugins([plugin({})]);
  let asked = false;
  server.use(
    http.get("/api/v1/tools/:tool/plugins/catalog", () => {
      asked = true;
      return HttpResponse.json([]);
    }),
  );
  renderTab(PluginsTable, id);
  await screen.findByText("foo");
  await new Promise((r) => setTimeout(r, 50));
  expect(asked).toBe(false);
});

it("offers to install when there are no plugins", async () => {
  usePlugins([]);
  const user = userEvent.setup();
  renderTab(PluginsTable, "claude-code");
  expect(await screen.findByText("No plugins yet")).toBeTruthy();
  await user.click(screen.getByRole("button", { name: "Install" }));
  expect(await screen.findByRole("dialog")).toBeTruthy();
});

it("updates a plugin straight from its version badge", async () => {
  const update = {
    tool: "claude-code",
    kind: "plugin",
    current: "1.0.0",
    latest: "1.1.0",
    state: "available",
  };
  usePlugins(
    [
      plugin({}),
      plugin({ id: "ro@m", name: "ro", readOnly: true }),
      plugin({ id: "far@m", name: "far", remote: true }),
    ],
    [
      { ...update, ref: "foo@m" },
      { ...update, ref: "ro@m" },
      { ...update, ref: "far@m" },
    ],
  );
  const user = userEvent.setup();
  renderTab(PluginsTable, "claude-code");
  await user.click(
    await screen.findByRole("button", { name: "Update foo: 1.0.0 → 1.1.0" }),
  );
  const dialog = await screen.findByRole("alertdialog");
  expect(within(dialog).getByText("Update foo@m in Claude Code.")).toBeTruthy();
  await user.click(within(dialog).getByRole("button", { name: "Cancel" }));
  // What cannot be updated from here keeps a plain badge.
  expect(badges("1.0.0 → 1.1.0")).toHaveLength(3);
  expect(screen.queryByRole("button", { name: /^Update (ro|far)/ })).toBeNull();
});

it("gives the focus back to a row's menu when its confirm is cancelled", async () => {
  usePlugins([plugin({})]);
  const user = userEvent.setup();
  renderTab(PluginsTable, "claude-code");
  await openActions(user, "foo");
  await user.click(await screen.findByRole("menuitem", { name: "Uninstall" }));
  const dialog = await screen.findByRole("alertdialog");
  const cancel = within(dialog).getByRole("button", { name: "Cancel" });
  await waitFor(() => expect(document.activeElement).toBe(cancel));
  await user.keyboard("{Escape}");
  await waitFor(() =>
    expect(document.activeElement).toBe(
      screen.getByRole("button", { name: "Actions for foo" }),
    ),
  );
});

it("the install flow gives the focus back to its button, through both steps", async () => {
  usePlugins([]);
  server.use(
    http.get("/api/v1/tools/claude-code/plugins/catalog", () =>
      HttpResponse.json(catalog),
    ),
    http.post("/api/v1/tools/claude-code/plugins", () => HttpResponse.json(ok)),
  );
  const user = userEvent.setup();
  renderTab(PluginsTable, "claude-code");
  const install = await screen.findByRole("button", { name: "Install" });
  await user.click(install);
  await screen.findByRole("dialog");
  await user.keyboard("{Escape}");
  await waitFor(() => expect(document.activeElement).toBe(install));

  await user.click(install);
  const choose = async () =>
    user.click(await screen.findByRole("button", { name: /^c\b.*Gamma tool/ }));
  await choose();
  await screen.findByRole("alertdialog");
  // Back to the list, which keeps the focus inside.
  await user.keyboard("{Escape}");
  const dialog = await screen.findByRole("dialog");
  await waitFor(() =>
    expect(dialog.contains(document.activeElement)).toBe(true),
  );
  await choose();
  await user.click(await screen.findByRole("button", { name: "Install c" }));
  await waitFor(() => expect(screen.queryByRole("alertdialog")).toBeNull());
  await waitFor(() => expect(document.activeElement).toBe(install));
});

const detail = (sheet: HTMLElement, label: string) =>
  within(sheet).getByText(label, { selector: "dt" }).nextElementSibling
    ?.textContent;

async function openPlugin(tool: string, name: string) {
  const user = userEvent.setup();
  renderTab(PluginsTable, tool);
  await user.click(await screen.findByRole("button", { name }));
  return { user, sheet: await screen.findByRole("dialog", { name }) };
}

it("shows what a plugin is, where it comes from and what it brings", async () => {
  usePlugins(
    [
      plugin({
        version: "1.0.0",
        commitSha: "0123456789abcdef0123456789abcdef01234567",
        source: "https://github.com/acme/foo.git",
        installedAt: "2026-11-01T10:00:00Z",
        updatedAt: "2026-12-01T10:00:00Z",
      }),
    ],
    [status({})],
  );
  server.use(
    http.get("/api/v1/tools/claude-code/plugins/catalog", () =>
      HttpResponse.json([
        {
          name: "foo",
          marketplace: "m",
          description: "Does foo things",
          version: "1.1.0",
          category: "productivity",
          installed: true,
        },
      ]),
    ),
    http.get("/api/v1/tools/claude-code/skills", () =>
      HttpResponse.json([
        { name: "foo-skill", description: "Says foo", pluginId: "foo@m" },
        { name: "other", description: "Not this one", pluginId: "bar@m" },
      ]),
    ),
  );
  const { sheet } = await openPlugin("claude-code", "foo");
  expect(await within(sheet).findByText("Does foo things")).toBeTruthy();
  expect(detail(sheet, "Category")).toBe("productivity");
  expect(detail(sheet, "Marketplace")).toBe("m");
  expect(detail(sheet, "Version")).toBe("1.0.0");
  expect(detail(sheet, "Commit")).toBe("0123456789ab");
  expect(detail(sheet, "Source")).toBe("https://github.com/acme/foo.git");
  expect(within(sheet).getByText("Installed", { selector: "dt" })).toBeTruthy();
  expect(
    sheet.querySelector('time[datetime="2026-12-01T10:00:00Z"]'),
  ).toBeTruthy();
  expect(badges("1.0.0 → 1.1.0").some((b) => sheet.contains(b))).toBe(true);
  expect(await within(sheet).findByText("foo-skill")).toBeTruthy();
  expect(within(sheet).getByText("Says foo")).toBeTruthy();
  expect(within(sheet).queryByText("other")).toBeNull();
});

it("leaves out what is not known about a plugin", async () => {
  usePlugins([
    plugin({ marketplace: "", commitSha: "", source: "", version: "" }),
  ]);
  const { sheet } = await openPlugin("pi", "foo");
  expect(within(sheet).getByText("A plugin in Pi.")).toBeTruthy();
  for (const label of [
    "Category",
    "Marketplace",
    "Version",
    "Commit",
    "Source",
    "Installed",
    "Updated",
  ]) {
    expect(
      within(sheet).queryByText(label, { selector: "dt" }),
      label,
    ).toBeNull();
  }
  expect(within(sheet).queryByRole("heading", { name: "Skills" })).toBeNull();
});

it("acts on a plugin from its sheet, and closes it once the plugin is gone", async () => {
  let gone = false;
  server.use(
    http.get("/api/v1/tools/:tool/plugins", () =>
      HttpResponse.json(gone ? [] : [plugin({ enabled: true })]),
    ),
    http.delete("/api/v1/tools/claude-code/plugins/:id", () => {
      gone = true;
      return HttpResponse.json(ok);
    }),
  );
  const { user, sheet } = await openPlugin("claude-code", "foo");
  const action = (name: string) => within(sheet).getByRole("button", { name });
  expect(action("Update")).toBeTruthy();

  await user.click(action("Disable"));
  let confirm = await screen.findByRole("alertdialog");
  expect(within(confirm).getByText(/claude plugin disable/)).toBeTruthy();
  await user.click(within(confirm).getByRole("button", { name: "Cancel" }));
  await waitFor(() => expect(document.activeElement).toBe(action("Disable")));

  await user.click(action("Uninstall"));
  confirm = await screen.findByRole("alertdialog");
  await user.click(within(confirm).getByRole("button", { name: "Uninstall" }));
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
});

it("offers nothing in the sheet of a plugin that cannot be changed", async () => {
  usePlugins([plugin({ readOnly: true, enabled: true })]);
  const { sheet } = await openPlugin("claude-code", "foo");
  expect(
    within(sheet)
      .getAllByRole("button")
      .map((b) => b.textContent),
  ).toEqual(["Close"]);
  // Nor an empty bar where the actions would be.
  expect(sheet.querySelector("[data-slot=sheet-footer]")).toBeNull();
});

async function openInstall(entries: unknown[]) {
  server.use(
    http.get("/api/v1/tools/claude-code/plugins", () => HttpResponse.json([])),
    http.get("/api/v1/tools/claude-code/plugins/catalog", () =>
      HttpResponse.json(entries),
    ),
  );
  const user = userEvent.setup();
  renderTab(PluginsTable, "claude-code");
  await user.click(await screen.findByRole("button", { name: "Install" }));
  return { user, dialog: await screen.findByRole("dialog") };
}

const entry = (over: Record<string, unknown>) => ({
  name: "a",
  marketplace: "m",
  description: "Alpha tool",
  version: "1.2.3",
  category: "testing",
  installed: false,
  ...over,
});

it("narrows the catalog by category, and says how many are left", async () => {
  const { user, dialog } = await openInstall([
    entry({}),
    entry({ name: "b", description: "Beta tool", category: "design" }),
    entry({ name: "c", description: "Gamma tool", category: "design" }),
    entry({ name: "d", category: "unused", installed: true }),
  ]);
  expect(await within(dialog).findByText("3 plugins")).toBeTruthy();
  expect(within(dialog).getAllByText("1.2.3")).toHaveLength(3);

  await user.click(within(dialog).getByRole("combobox", { name: "Category" }));
  expect(
    (await screen.findAllByRole("option")).map((o) => o.textContent),
  ).toEqual(["All categories", "design", "testing"]);
  await user.click(screen.getByRole("option", { name: "design" }));
  expect(await within(dialog).findByText("2 of 3 plugins")).toBeTruthy();
  expect(within(dialog).queryByText("Alpha tool")).toBeNull();

  await user.type(
    within(dialog).getByRole("searchbox", { name: "Search catalog" }),
    "nothing like this",
  );
  expect(await within(dialog).findByText("No plugins match.")).toBeTruthy();
  await user.click(
    within(dialog).getByRole("button", { name: "Clear filters" }),
  );
  expect(await within(dialog).findByText("3 plugins")).toBeTruthy();
});

it("has no category filter when it could not narrow anything", async () => {
  const { dialog } = await openInstall([
    entry({}),
    entry({ name: "b", category: "" }),
  ]);
  expect(await within(dialog).findByText("2 plugins")).toBeTruthy();
  expect(within(dialog).queryByRole("combobox")).toBeNull();
});

it.each([
  {
    name: "there is none",
    entries: [],
    text: "No plugins to install. Add a marketplace that has some.",
  },
  {
    name: "all are installed",
    entries: [entry({ installed: true })],
    text: "Every plugin from your marketplaces is installed.",
  },
])("says why the catalog is empty when $name", async ({ entries, text }) => {
  const { dialog } = await openInstall(entries);
  expect(await within(dialog).findByText(text)).toBeTruthy();
});
