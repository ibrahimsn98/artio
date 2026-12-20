import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { expect, it } from "vitest";
import { renderTab } from "@/test/render";
import { server } from "@/test/server";
import { SkillsTable } from "./skills-table";

const skill = (over: Record<string, unknown>) => ({
  name: "alpha",
  description: "Alpha skill",
  path: "$HOME/.claude/skills/alpha",
  origin: "user",
  symlink: false,
  readOnly: false,
  scope: "user",
  ...over,
});

const ok = { commands: [], output: "", file: "", restartHint: false };

function useSkills(items: unknown[]) {
  server.use(
    http.get("/api/v1/tools/:tool/skills", () => HttpResponse.json(items)),
  );
}

async function openActions(
  user: ReturnType<typeof userEvent.setup>,
  name: string,
) {
  const row = (await screen.findByText(name)).closest("tr") as HTMLElement;
  await user.click(
    within(row).getByRole("button", { name: `Actions for ${name}` }),
  );
}

function useDetail(body: string, frontmatter: Record<string, unknown> = {}) {
  server.use(
    http.get("/api/v1/tools/claude-code/skills/alpha", () =>
      HttpResponse.json({ ...skill({}), frontmatter, body }),
    ),
  );
}

// The value next to a label in the sheet's list of details.
const detail = (sheet: HTMLElement, label: string) =>
  within(sheet).getByText(label, { selector: "dt" }).nextElementSibling
    ?.textContent;

async function openSheet(user: ReturnType<typeof userEvent.setup>) {
  renderTab(SkillsTable, "claude-code");
  await openActions(user, "alpha");
  await user.click(await screen.findByRole("menuitem", { name: "View" }));
  return await screen.findByRole("dialog");
}

it("skill sheet renders markdown body", async () => {
  useSkills([skill({})]);
  useDetail(
    "# Heading\n\nSome **bold** text.\n\n| a | b |\n|---|---|\n| 1 | 2 |\n",
    {
      name: "alpha",
      license: "MIT",
    },
  );
  const user = userEvent.setup();
  const sheet = await openSheet(user);
  expect(
    (await within(sheet).findByRole("heading", { name: "Heading" })).tagName,
  ).toBe("H1");
  expect(within(sheet).getByText("bold").tagName).toBe("STRONG");
  // remark-gfm: tables.
  expect(within(sheet).getByRole("columnheader", { name: "a" })).toBeTruthy();
  // The rest of the frontmatter; the name is the title already.
  expect(detail(sheet, "license")).toBe("MIT");
  expect(within(sheet).queryByText("name", { selector: "dt" })).toBeNull();
});

it("skill body renders raw html as text or nothing, never elements", async () => {
  useSkills([skill({})]);
  useDetail(
    'Before <script>window.__pwned = 1</script> <b id="raw">raw bold</b> <img src=x onerror="window.__pwned = 2"> after',
  );
  const user = userEvent.setup();
  const sheet = await openSheet(user);
  await within(sheet).findByText(/Before/);
  expect(sheet.querySelector("script")).toBeNull();
  expect(sheet.querySelector("#raw")).toBeNull();
  expect(sheet.querySelector("b")).toBeNull();
  expect(sheet.querySelector("img")).toBeNull();
  expect((window as unknown as { __pwned?: number }).__pwned).toBeUndefined();
});

it("skill body links are hardened and javascript: urls are blocked", async () => {
  useSkills([skill({})]);
  useDetail("[ok](https://example.com/x) and [bad](javascript:alert(1))");
  const user = userEvent.setup();
  const sheet = await openSheet(user);
  const ok = await within(sheet).findByRole("link", { name: "ok" });
  expect(ok.getAttribute("href")).toBe("https://example.com/x");
  expect(ok.getAttribute("target")).toBe("_blank");
  expect(ok.getAttribute("rel")).toBe("noopener noreferrer");
  for (const a of Array.from(sheet.querySelectorAll("a"))) {
    expect(a.getAttribute("href") ?? "").not.toMatch(/^javascript:/i);
  }
});

it("delete hidden for read-only skills", async () => {
  useSkills([skill({ readOnly: true })]);
  const user = userEvent.setup();
  renderTab(SkillsTable, "claude-code");
  await openActions(user, "alpha");
  expect(await screen.findByRole("menuitem", { name: "View" })).toBeTruthy();
  expect(screen.queryByRole("menuitem", { name: "Delete" })).toBeNull();
});

it("delete confirms the path it will delete", async () => {
  useSkills([skill({})]);
  let deleted = 0;
  server.use(
    http.delete("/api/v1/tools/claude-code/skills/alpha", () => {
      deleted++;
      return HttpResponse.json(ok);
    }),
  );
  const user = userEvent.setup();
  renderTab(SkillsTable, "claude-code");
  await openActions(user, "alpha");
  await user.click(await screen.findByRole("menuitem", { name: "Delete" }));
  expect(screen.getByText("This will delete:")).toBeTruthy();
  expect(screen.queryByText("This will edit:")).toBeNull();
  expect(screen.getByText("$HOME/.claude/skills/alpha")).toBeTruthy();
  await user.click(screen.getByRole("button", { name: "Delete" }));
  await waitFor(() => expect(deleted).toBe(1));
});

it("delete confirms the skill's real path, not the capability's template", async () => {
  // OpenCode also reads skill/ (singular); the template says skills/.
  useSkills([skill({ name: "k2", path: "$HOME/.config/opencode/skill/k2" })]);
  const user = userEvent.setup();
  renderTab(SkillsTable, "opencode");
  await openActions(user, "k2");
  await user.click(await screen.findByRole("menuitem", { name: "Delete" }));
  const dialog = await screen.findByRole("alertdialog");
  expect(
    within(dialog).getByText("$HOME/.config/opencode/skill/k2"),
  ).toBeTruthy();
  expect(
    within(dialog).queryByText("$HOME/.config/opencode/skills/k2"),
  ).toBeNull();
});

it("shared skill delete explains it only removes the link", async () => {
  useSkills([skill({ origin: "shared", symlink: true })]);
  const user = userEvent.setup();
  renderTab(SkillsTable, "claude-code");
  await openActions(user, "alpha");
  await user.click(await screen.findByRole("menuitem", { name: "Delete" }));
  expect(
    await screen.findByText(
      "Removes the link; the shared skill stays in ~/.agents/skills.",
    ),
  ).toBeTruthy();
});

it("update only for shared skills", async () => {
  useSkills([
    skill({ name: "alpha", origin: "shared" }),
    skill({ name: "beta", origin: "user" }),
  ]);
  let updated = 0;
  server.use(
    http.post("/api/v1/tools/claude-code/skills/alpha/update", () => {
      updated++;
      return HttpResponse.json(ok);
    }),
  );
  const user = userEvent.setup();
  renderTab(SkillsTable, "claude-code");
  await openActions(user, "alpha");
  await user.click(await screen.findByRole("menuitem", { name: "Update" }));
  expect(
    await screen.findByText("npx --yes skills@1 update -g alpha"),
  ).toBeTruthy();
  // A shared skill is linked into every tool: the update reaches them all.
  expect(
    screen.getByText(
      "Update alpha for Claude Code. Shared skill: updating it affects every tool that links it.",
    ),
  ).toBeTruthy();
  await user.click(screen.getByRole("button", { name: "Update" }));
  await waitFor(() => expect(updated).toBe(1));
  await openActions(user, "beta");
  await screen.findByRole("menuitem", { name: "Delete" });
  expect(screen.queryByRole("menuitem", { name: "Update" })).toBeNull();
});

it("names every origin, in one neutral color", async () => {
  useSkills(
    ["user", "plugin", "shared", "system"].map((origin) =>
      skill({ name: `s-${origin}`, origin }),
    ),
  );
  renderTab(SkillsTable, "claude-code");
  await screen.findByText("s-user");
  const badges = ["User", "Plugin", "Shared", "System"].map(
    (label) => screen.getByText(label).dataset,
  );
  expect(badges.map((b) => b.slot)).toEqual(Array(4).fill("badge"));
  expect(new Set(badges.map((b) => b.variant)).size).toBe(1);
});

it("leaves out the scope, which is always the user's", async () => {
  useSkills([skill({})]);
  renderTab(SkillsTable, "claude-code");
  await screen.findByText("alpha");
  const headers = screen.getAllByRole("columnheader").map((h) => h.textContent);
  expect(headers).toEqual(["Name", "Description", "Origin", "Actions"]);
});

it("filters skills by where they come from", async () => {
  useSkills([
    skill({}),
    skill({ name: "beta", origin: "plugin" }),
    skill({ name: "gamma", origin: "plugin" }),
  ]);
  const user = userEvent.setup();
  renderTab(SkillsTable, "claude-code");
  await screen.findByText("alpha");
  await user.click(
    screen.getByRole("button", { name: "Origin", expanded: false }),
  );
  await user.click(
    await screen.findByRole("menuitemradio", { name: "Plugin" }),
  );
  expect(screen.queryByText("alpha")).toBeNull();
  expect(screen.getByText("beta")).toBeTruthy();
  // Only the origins that occur are offered.
  await user.click(screen.getByRole("button", { name: "Origin: Plugin" }));
  const options = await screen.findAllByRole("menuitemradio");
  expect(options.map((o) => o.textContent)).toEqual(["All", "User", "Plugin"]);
});

it("says what skills are when there are none", async () => {
  useSkills([]);
  renderTab(SkillsTable, "claude-code");
  expect(await screen.findByText("No skills yet")).toBeTruthy();
});

it("opens a skill from its name, and gives the focus back", async () => {
  useSkills([skill({})]);
  useDetail("Body text");
  const user = userEvent.setup();
  renderTab(SkillsTable, "claude-code");
  const name = await screen.findByRole("button", { name: "alpha" });
  await user.click(name);
  const sheet = await screen.findByRole("dialog", { name: "alpha" });
  expect(await within(sheet).findByText("Body text")).toBeTruthy();
  await user.keyboard("{Escape}");
  await waitFor(() => expect(document.activeElement).toBe(name));
});

it("says where a shared skill comes from and where it lives", async () => {
  const shared = skill({
    origin: "shared",
    symlink: true,
    target: "$HOME/.agents/skills/alpha",
    source: {
      repo: "acme/skills",
      url: "https://github.com/acme/skills.git",
      commit: "0123456789abcdef0123456789abcdef01234567",
    },
  });
  useSkills([shared]);
  server.use(
    http.get("/api/v1/tools/claude-code/skills/alpha", () =>
      HttpResponse.json({
        ...shared,
        frontmatter: { name: "alpha", description: "Alpha skill" },
        body: "Body",
      }),
    ),
  );
  const sheet = await openSheet(userEvent.setup());
  await within(sheet).findByText("Body");
  // The description is at the top, and only there.
  expect(within(sheet).getAllByText("Alpha skill")).toHaveLength(1);
  expect(within(sheet).getByText("Shared")).toBeTruthy();
  expect(detail(sheet, "Folder")).toBe("$HOME/.claude/skills/alpha");
  expect(detail(sheet, "Links to")).toBe("$HOME/.agents/skills/alpha");
  expect(detail(sheet, "Source")).toBe("acme/skills at 0123456789ab");
});

it("says which plugin a skill comes from", async () => {
  useSkills([skill({ origin: "plugin", pluginId: "kit@m", readOnly: true })]);
  useDetail("Body");
  const sheet = await openSheet(userEvent.setup());
  expect(detail(sheet, "Plugin")).toBe("kit@m");
  expect(within(sheet).queryByText("Links to")).toBeNull();
});

// The page may load no outside images, so they would only show as broken.
it("shows the words for an image in a skill", async () => {
  useSkills([skill({})]);
  useDetail("See ![the diagram](https://example.com/x.png) first.");
  const sheet = await openSheet(userEvent.setup());
  expect(await within(sheet).findByText(/the diagram/)).toBeTruthy();
  expect(sheet.querySelector("img")).toBeNull();
});

const DAY_MS = 24 * 60 * 60 * 1000;
const used = (daysAgo: number, count = 12) => ({
  // A minute more, so that a slow test still rounds to the same day.
  lastUsedAt: new Date(Date.now() - daysAgo * DAY_MS - 60_000).toISOString(),
  count,
});
const rowOf = (name: string) =>
  screen.getByText(name).closest("tr") as HTMLElement;
const names = () =>
  screen
    .getAllByRole("row")
    .slice(1)
    .map((r) => within(r).getAllByRole("cell")[0]?.textContent);

it("shows when each skill was last used", async () => {
  useSkills([skill({ usage: used(3) }), skill({ name: "beta" })]);
  renderTab(SkillsTable, "claude-code");
  await screen.findByText("alpha");
  const headers = screen.getAllByRole("columnheader").map((h) => h.textContent);
  expect(headers).toEqual([
    "Name",
    "Description",
    "Origin",
    "Last used",
    "Actions",
  ]);
  expect(within(rowOf("alpha")).getByText("3 days ago")).toBeTruthy();
  // Not "never": the tool may have started its record later.
  expect(within(rowOf("beta")).getByText("No recorded use")).toBeTruthy();
});

it("sorts by last use, with the skills nobody used first", async () => {
  useSkills([
    skill({ name: "old", usage: used(90) }),
    skill({ name: "unused" }),
    skill({ name: "new", usage: used(1) }),
  ]);
  const user = userEvent.setup();
  renderTab(SkillsTable, "claude-code");
  await screen.findByText("old");
  await user.click(screen.getByRole("button", { name: "Last used" }));
  expect(names()).toEqual(["unused", "old", "new"]);
  await user.click(screen.getByRole("button", { name: "Last used" }));
  expect(names()).toEqual(["new", "old", "unused"]);
});

it("keeps a sort by last use from the address", async () => {
  useSkills([
    skill({ name: "old", usage: used(90) }),
    skill({ name: "new", usage: used(1) }),
  ]);
  renderTab(SkillsTable, "claude-code", { sort: "used:desc" });
  await screen.findByText("old");
  expect(names()).toEqual(["new", "old"]);
});

it("does not search the time behind the last use", async () => {
  useSkills([skill({ usage: used(3) })]);
  const user = userEvent.setup();
  renderTab(SkillsTable, "claude-code");
  await screen.findByText("alpha");
  await user.type(screen.getByRole("textbox", { name: "Filter skills" }), "1");
  expect(screen.getByText("No results.")).toBeTruthy();
});

it.each([
  ["3 days ago (12 uses)", used(3)],
  ["yesterday (1 use)", used(1, 1)],
])("says in the sheet how often a skill was used: %s", async (text, usage) => {
  useSkills([skill({ usage })]);
  useDetail("Body");
  const sheet = await openSheet(userEvent.setup());
  expect(detail(sheet, "Last used")).toBe(text);
});

it("says in the sheet that a skill has no recorded use", async () => {
  useSkills([skill({}), skill({ name: "beta", usage: used(3) })]);
  useDetail("Body");
  const sheet = await openSheet(userEvent.setup());
  expect(detail(sheet, "Last used")).toBe("No recorded use");
});

// Saying "no recorded use" about every skill would make them all look safe to
// delete.
it("says nothing about use when the tool has no record", async () => {
  useSkills([skill({}), skill({ name: "beta" })]);
  useDetail("Body");
  const sheet = await openSheet(userEvent.setup());
  expect(screen.queryByText("Last used")).toBeNull();
  expect(screen.queryByText("No recorded use")).toBeNull();
  expect(within(sheet).getByText("Folder")).toBeTruthy();
});
