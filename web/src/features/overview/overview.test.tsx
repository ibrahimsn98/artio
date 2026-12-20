import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { expect, it } from "vitest";
import { App } from "@/app";
import type { UpdateStatus } from "@/features/updates/columns";
import { tools } from "@/test/fixtures";
import { server } from "@/test/server";

const item = (over: Partial<UpdateStatus>): UpdateStatus => ({
  tool: "claude-code",
  kind: "plugin",
  ref: "a@m",
  current: "1",
  latest: "2",
  state: "available",
  ...over,
});

const CHECKED_AT = "2026-12-20T10:00:00Z";

function useItems(items: UpdateStatus[], checkedAt: string | undefined) {
  server.use(
    http.get("/api/v1/updates", () =>
      HttpResponse.json({ stale: false, items, checkedAt }),
    ),
  );
}

async function openOverview() {
  const user = userEvent.setup();
  render(<App initialPath="/" />);
  const main = await screen.findByRole("main");
  await within(main).findByRole("heading", { name: "Claude Code" });
  return { user, main };
}

const cardOf = (main: HTMLElement, name: string) =>
  within(main)
    .getByRole("heading", { name })
    .closest("[data-slot=card]") as HTMLElement;

const searchOf = (link: HTMLElement) =>
  decodeURIComponent((link as HTMLAnchorElement).search.replaceAll("+", " "));

const attention = (main: HTMLElement) =>
  within(main).findByRole("region", { name: "Updates" });

it("shows how much each tool has, and each number leads to its list", async () => {
  server.use(
    http.get("/api/v1/tools/:tool/plugins", () =>
      HttpResponse.json([{ name: "a" }, { name: "b" }, { name: "c" }]),
    ),
    http.get("/api/v1/tools/:tool/mcp-servers", () =>
      HttpResponse.json([{ name: "s" }]),
    ),
  );
  const { main } = await openOverview();
  const card = cardOf(main, "Pi");
  const link = await within(card).findByRole("link", { name: "3 Plugins" });
  expect(link.getAttribute("href")).toBe("/tools/pi/plugins");
  expect(
    within(card).getByRole("link", { name: "0 Skills" }).getAttribute("href"),
  ).toBe("/tools/pi/skills");
  expect(
    within(card)
      .getByRole("link", { name: "1 MCP server" })
      .getAttribute("href"),
  ).toBe("/tools/pi/mcp");
});

it("says where the updates are, and leads to them", async () => {
  useItems(
    [
      item({}),
      item({ ref: "b@m" }),
      item({ tool: "omp", ref: "c@m" }),
      item({ ref: "d@m", state: "up-to-date" }),
    ],
    CHECKED_AT,
  );
  const { user, main } = await openOverview();
  const card = await attention(main);
  expect(await within(card).findByText("3 updates available")).toBeTruthy();
  expect(within(card).getByText("2 in Claude Code, 1 in OMP")).toBeTruthy();
  expect(within(card).getByRole("button", { name: "Update all" })).toBeTruthy();
  await user.click(within(card).getByRole("link", { name: "Review" }));
  expect(await screen.findByRole("heading", { name: "Updates" })).toBeTruthy();
});

it("leads to the reasons when items could not be checked", async () => {
  useItems(
    [
      item({ ref: "good@m", state: "up-to-date" }),
      item({ ref: "bad@m", state: "error", error: "no network" }),
    ],
    CHECKED_AT,
  );
  const { user, main } = await openOverview();
  const card = await attention(main);
  expect(await within(card).findByText("Couldn't check 1 item")).toBeTruthy();
  expect(within(card).queryByText(/up to date/i)).toBeNull();
  await user.click(within(card).getByRole("link", { name: "See why" }));
  expect(await screen.findByText("no network")).toBeTruthy();
});

it.each([
  {
    name: "everything is current",
    items: [item({ state: "up-to-date" })],
    checkedAt: CHECKED_AT,
    text: "Everything is up to date.",
  },
  {
    name: "the rest can never be checked",
    items: [item({ state: "up-to-date" }), item({ state: "unknown" })],
    checkedAt: CHECKED_AT,
    text: "No updates found.",
  },
  {
    name: "nothing is installed",
    items: [],
    checkedAt: CHECKED_AT,
    text: "Nothing to check.",
  },
  {
    name: "no check has run",
    items: [],
    checkedAt: undefined,
    text: "Not checked for updates yet.",
  },
])("says so in one line when $name", async ({ items, checkedAt, text }) => {
  useItems(items, checkedAt);
  const { main } = await openOverview();
  const card = await attention(main);
  expect(await within(card).findByText(text)).toBeTruthy();
  expect(within(card).queryByRole("link")).toBeNull();
  expect(within(card).queryByRole("button")).toBeNull();
});

it("does not say that there are no updates when nothing could be checked", async () => {
  useItems([item({ state: "unknown" })], CHECKED_AT);
  const { main } = await openOverview();
  const card = await attention(main);
  expect(
    await within(card).findByText("Couldn't check 1 of 1 item."),
  ).toBeTruthy();
  expect(within(card).getByRole("link", { name: "See why" })).toBeTruthy();
});

it("marks each tool with its own state", async () => {
  useItems(
    [
      item({}),
      // An update matters more than what could not be checked.
      item({ ref: "b@m", state: "error" }),
      item({ tool: "codex", state: "unknown" }),
      item({ tool: "codex", ref: "b@m", state: "up-to-date" }),
      item({ tool: "omp", state: "up-to-date" }),
    ],
    CHECKED_AT,
  );
  const { main } = await openOverview();
  await attention(main);
  const update = await within(cardOf(main, "Claude Code")).findByRole("link", {
    name: "1 update",
  });
  expect(searchOf(update)).toBe('?f={"tool":"Claude Code"}');
  const missed = within(cardOf(main, "Codex")).getByRole("link", {
    name: "1 not checked",
  });
  expect(searchOf(missed)).toBe('?all=true&sort=state:asc&f={"tool":"Codex"}');
  expect(within(cardOf(main, "OMP")).getByText("Up to date")).toBeTruthy();
  // Nothing was checked for it, so there is nothing to say.
  expect(within(cardOf(main, "Pi")).queryByText("Up to date")).toBeNull();
});

it("offers to set the folder of a tool that was not found", async () => {
  server.use(
    http.get("/api/v1/tools", () =>
      HttpResponse.json(
        tools.map((t) =>
          t.id === "codex" ? { ...t, detected: false, version: "" } : t,
        ),
      ),
    ),
  );
  const { main } = await openOverview();
  const card = cardOf(main, "Codex");
  expect(within(card).getByText("Not found")).toBeTruthy();
  expect(within(card).getByText("~/.codex")).toBeTruthy();
  expect(
    within(card)
      .getByRole("link", { name: "Set its folder" })
      .getAttribute("href"),
  ).toBe("/settings?tool=codex");
});

it("keeps the tools in view when the updates cannot be loaded", async () => {
  let fail = true;
  server.use(
    http.get("/api/v1/updates", () =>
      fail
        ? // The app tries again by itself after a 5xx.
          HttpResponse.json({ title: "Boom", status: 400 }, { status: 400 })
        : HttpResponse.json({
            stale: false,
            items: [item({ state: "up-to-date" })],
            checkedAt: CHECKED_AT,
          }),
    ),
  );
  const { user, main } = await openOverview();
  const card = await attention(main);
  expect(
    await within(card).findByText("Couldn't load updates: Boom"),
  ).toBeTruthy();
  fail = false;
  await user.click(within(card).getByRole("button", { name: "Try again" }));
  await waitFor(() =>
    expect(within(card).getByText("Everything is up to date.")).toBeTruthy(),
  );
});
