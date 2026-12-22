import { cleanup, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { expect, it } from "vitest";
import { renderTab } from "@/test/render";
import { server } from "@/test/server";
import { MarketplacesTable } from "./marketplaces-table";
import { marketplaceSourceSchema } from "./source-schema";

const marketplace = {
  name: "m",
  source: { type: "github", value: "acme/market" },
  location: "$HOME/.claude/plugins/marketplaces/m",
  autoUpdate: false,
  scope: "user",
};

const ok = { commands: [], output: "", file: "", restartHint: false };

function useList() {
  server.use(
    http.get("/api/v1/tools/:tool/marketplaces", () =>
      HttpResponse.json([marketplace]),
    ),
  );
}

it("add marketplace validates github owner/repo", async () => {
  useList();
  const bodies: unknown[] = [];
  server.use(
    http.post("/api/v1/tools/claude-code/marketplaces", async ({ request }) => {
      bodies.push(await request.json());
      return HttpResponse.json(ok);
    }),
  );
  const user = userEvent.setup();
  renderTab(MarketplacesTable, "claude-code");
  await user.click(
    await screen.findByRole("button", { name: "Add marketplace" }),
  );
  const dialog = await screen.findByRole("dialog");
  const value = within(dialog).getByLabelText("Source");
  await user.type(value, "not-a-repo");
  await user.click(within(dialog).getByRole("button", { name: "Continue" }));
  expect(
    await within(dialog).findByText("Enter the repository as owner/repo."),
  ).toBeTruthy();
  expect(bodies).toEqual([]);

  await user.clear(value);
  await user.type(value, "acme/market");
  await user.click(within(dialog).getByRole("button", { name: "Continue" }));
  expect(
    await screen.findByText(
      "claude plugin marketplace add --scope user -- acme/market",
    ),
  ).toBeTruthy();
  await user.click(screen.getByRole("button", { name: "Add" }));
  await waitFor(() =>
    expect(bodies).toEqual([
      { source: { type: "github", value: "acme/market" } },
    ]),
  );
  // The whole flow closes on success; it does not fall back to the form.
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  expect(screen.queryByRole("alertdialog")).toBeNull();
});

async function openAdd(tool: string) {
  const user = userEvent.setup();
  renderTab(MarketplacesTable, tool);
  await user.click(
    await screen.findByRole("button", { name: "Add marketplace" }),
  );
  // The dialog on screen: it closes while the confirm is open.
  const dialog = within(document.body);
  await screen.findByRole("dialog");
  const choose = async (type: string) => {
    await user.click(dialog.getByRole("combobox", { name: "Type" }));
    await user.click(await screen.findByRole("option", { name: type }));
  };
  const next = () =>
    user.click(dialog.getByRole("button", { name: "Continue" }));
  return { user, dialog, choose, next };
}

it("says what each type of source looks like, and what is wrong in plain words", async () => {
  useList();
  const { user, dialog, choose, next } = await openAdd("claude-code");
  const source = () => dialog.getByLabelText("Source") as HTMLInputElement;

  await user.click(dialog.getByRole("combobox", { name: "Type" }));
  expect(
    (await screen.findAllByRole("option")).map((o) => o.textContent),
  ).toEqual([
    "GitHub repository",
    "Git address",
    "Web address",
    "Folder on this computer",
  ]);
  await user.keyboard("{Escape}");

  for (const [type, example, bad, error] of [
    [
      "GitHub repository",
      "owner/repo",
      "owner",
      "Enter the repository as owner/repo.",
    ],
    [
      "Git address",
      "https://example.com/team/plugins.git",
      "example.com/x.git",
      "Enter an address that starts with https://, http://, ssh:// or git@host:",
    ],
    [
      "Web address",
      "https://example.com/marketplace.json",
      "example.com/m.json",
      "Enter an address that starts with https:// or http://",
    ],
    [
      "Folder on this computer",
      "/path/to/marketplace",
      "~/market",
      "Enter the full path of the folder, starting with /",
    ],
  ] as const) {
    await choose(type);
    // An error about the type before does not stay.
    expect(dialog.queryByRole("alert")).toBeNull();
    expect(source().placeholder).toBe(example);
    for (const value of ["", bad, "-x"]) {
      await user.clear(source());
      if (value) await user.type(source(), value);
      await next();
      expect((await dialog.findByRole("alert")).textContent).toBe(error);
    }
  }
});

it("asks for a branch only where the tool can use one", async () => {
  useList();
  const omp = await openAdd("omp");
  expect(omp.dialog.queryByLabelText(/Branch/)).toBeNull();
  cleanup();
  const claude = await openAdd("claude-code");
  expect(
    claude.dialog.getByLabelText("Branch, tag or commit (optional)"),
  ).toBeTruthy();
});

it("adds a Claude Code marketplace at a branch, naming it in the command", async () => {
  useList();
  const { user, dialog, next } = await openAdd("claude-code");
  await user.type(dialog.getByLabelText("Source"), "acme/market");
  await user.type(
    dialog.getByLabelText("Branch, tag or commit (optional)"),
    "v2",
  );
  await next();
  expect(
    await screen.findByText(
      "claude plugin marketplace add --scope user -- acme/market#v2",
    ),
  ).toBeTruthy();
});

it.each([
  [
    "claude-code",
    'Enter the repository as owner/repo, and the branch in "Branch, tag or commit".',
  ],
  ["omp", "Enter the repository as owner/repo."],
])(
  "points %s's owner/repo#branch to the branch field, if it has one",
  async (tool, error) => {
    useList();
    const bodies: unknown[] = [];
    server.use(
      http.post(`/api/v1/tools/${tool}/marketplaces`, async ({ request }) => {
        bodies.push(await request.json());
        return HttpResponse.json(ok);
      }),
    );
    const { user, dialog, next } = await openAdd(tool);
    await user.type(dialog.getByLabelText("Source"), "acme/market#beta");
    await next();
    expect(await dialog.findByText(error)).toBeTruthy();
    expect(bodies).toEqual([]);
  },
);

it.each(["claude-code", "codex"])(
  "asks %s for no branch for a web address",
  async (tool) => {
    useList();
    const { dialog, choose } = await openAdd(tool);
    expect(dialog.getByLabelText(/Branch/)).toBeTruthy();
    await choose("Web address");
    expect(dialog.queryByLabelText(/Branch/)).toBeNull();
  },
);

it("adds a marketplace at a branch, but never a folder at one", async () => {
  useList();
  const { user, dialog, choose, next } = await openAdd("codex");
  const branch = () =>
    dialog.getByLabelText("Branch, tag or commit (optional)");
  await user.type(dialog.getByLabelText("Source"), "acme/market");
  await user.type(branch(), "-v2");
  await next();
  expect((await dialog.findByRole("alert")).textContent).toBe(
    "This cannot start with a dash.",
  );
  await user.clear(branch());
  await user.type(branch(), "v2");
  await next();
  expect(
    await screen.findByText(
      "codex plugin marketplace add --ref=v2 -- acme/market",
    ),
  ).toBeTruthy();
  await user.keyboard("{Escape}");

  // Back in the form, what was typed is still there.
  await screen.findByRole("dialog");
  expect((branch() as HTMLInputElement).value).toBe("v2");
  await choose("Folder on this computer");
  expect(dialog.queryByLabelText(/Branch/)).toBeNull();
  await user.clear(dialog.getByLabelText("Source"));
  await user.type(dialog.getByLabelText("Source"), "/code/market");
  await next();
  expect(
    await screen.findByText("codex plugin marketplace add -- /code/market"),
  ).toBeTruthy();
});

const cases: [string, string, string | undefined, boolean][] = [
  ["github", "owner/repo", undefined, true],
  ["github", "o.w-n_1/r.e-p_o", undefined, true],
  ["github", "owner", undefined, false],
  ["github", "owner/", undefined, false],
  ["github", "/repo", undefined, false],
  ["github", "./repo", undefined, false],
  ["github", "owner/..", undefined, false],
  ["github", "-owner/repo", undefined, false],
  ["github", "owner/-repo", undefined, false],
  ["github", "owner/re po", undefined, false],
  ["github", "owner/repo/extra", undefined, false],
  ["git", "https://h/x.git", undefined, true],
  ["git", "http://h/x.git", undefined, true],
  ["git", "ssh://git@h/x.git", undefined, true],
  ["git", "git@host:path/x.git", undefined, true],
  ["git", "git@host:", undefined, false],
  ["git", "git@a/b:path", undefined, false],
  ["git", "https://", undefined, false],
  ["git", "ftp://h/x", undefined, false],
  ["url", "https://h/m.json", undefined, true],
  ["url", "http://h/m.json", undefined, true],
  ["url", "ssh://h/m", undefined, false],
  ["local", "/abs/path", undefined, true],
  ["local", "rel/path", undefined, false],
  ["url", "-https://h", undefined, false],
  ["local", "-/abs", undefined, false],
  ["github", "owner/repo", "main", true],
  ["github", "owner/repo", "-bad", false],
];

it.each(cases)(
  "source schema %s %s ref=%s -> %s",
  (type, value, ref, valid) => {
    expect(
      marketplaceSourceSchema.safeParse({ type, value, ref }).success,
    ).toBe(valid);
  },
);

it("remove confirms with exact command and sends DELETE", async () => {
  useList();
  let deleted = 0;
  server.use(
    http.delete("/api/v1/tools/claude-code/marketplaces/m", () => {
      deleted++;
      return HttpResponse.json(ok);
    }),
  );
  const user = userEvent.setup();
  renderTab(MarketplacesTable, "claude-code");
  const row = (await screen.findByText("m")).closest("tr") as HTMLElement;
  await user.click(within(row).getByRole("button", { name: "Actions for m" }));
  await user.click(await screen.findByRole("menuitem", { name: "Remove" }));
  expect(
    await screen.findByText(
      "claude plugin marketplace remove --scope user -- m",
    ),
  ).toBeTruthy();
  await user.click(screen.getByRole("button", { name: "Remove" }));
  await waitFor(() => expect(deleted).toBe(1));
});

it("update action posts to the update endpoint", async () => {
  useList();
  let updated = 0;
  server.use(
    http.post("/api/v1/tools/claude-code/marketplaces/m/update", () => {
      updated++;
      return HttpResponse.json(ok);
    }),
  );
  const user = userEvent.setup();
  renderTab(MarketplacesTable, "claude-code");
  const row = (await screen.findByText("m")).closest("tr") as HTMLElement;
  await user.click(within(row).getByRole("button", { name: "Actions for m" }));
  await user.click(await screen.findByRole("menuitem", { name: "Update" }));
  await user.click(await screen.findByRole("button", { name: "Update" }));
  await waitFor(() => expect(updated).toBe(1));
});

it("gives the focus back when adding is cancelled", async () => {
  useList();
  const user = userEvent.setup();
  renderTab(MarketplacesTable, "claude-code");
  const add = await screen.findByRole("button", { name: "Add marketplace" });
  await user.click(add);
  const dialog = await screen.findByRole("dialog");
  await user.click(within(dialog).getByRole("button", { name: "Cancel" }));
  await waitFor(() => expect(document.activeElement).toBe(add));
});

async function openChange(tool: string) {
  const user = userEvent.setup();
  renderTab(MarketplacesTable, tool);
  const row = (await screen.findByText("m")).closest("tr") as HTMLElement;
  await user.click(within(row).getByRole("button", { name: "Actions for m" }));
  await user.click(
    await screen.findByRole("menuitem", { name: "Change source" }),
  );
  const dialog = await screen.findByRole("dialog");
  const source = () =>
    within(dialog).getByLabelText("Source") as HTMLInputElement;
  const next = () =>
    user.click(within(dialog).getByRole("button", { name: "Continue" }));
  return { user, dialog, source, next };
}

it("changes a source after naming the file it edits and the command", async () => {
  useList();
  const bodies: unknown[] = [];
  server.use(
    http.put(
      "/api/v1/tools/claude-code/marketplaces/m/source",
      async ({ request }) => {
        bodies.push(await request.json());
        return HttpResponse.json(ok);
      },
    ),
  );
  const { user, dialog, source, next } = await openChange("claude-code");
  expect(
    within(dialog).getByText(
      "Use this when its repository moved, or to follow another branch. Its plugins stay installed.",
    ),
  ).toBeTruthy();
  expect(source().value).toBe("acme/market");
  expect(
    within(dialog).getByRole("combobox", { name: "Type" }).textContent,
  ).toBe("GitHub repository");
  // The marketplace has no branch, so the field starts empty.
  expect(
    (
      within(dialog).getByLabelText(
        "Branch, tag or commit (optional)",
      ) as HTMLInputElement
    ).value,
  ).toBe("");

  await user.clear(source());
  await user.type(source(), "acme/moved");
  await next();
  const confirm = await screen.findByRole("alertdialog");
  expect(
    within(confirm).getByText("Move m in Claude Code to acme/moved."),
  ).toBeTruthy();
  expect(within(confirm).getByText("This will edit:")).toBeTruthy();
  expect(within(confirm).getByText("$HOME/.claude/settings.json")).toBeTruthy();
  expect(
    within(confirm).getByText(
      "claude plugin marketplace add --scope user -- acme/moved",
    ),
  ).toBeTruthy();
  await user.click(
    within(confirm).getByRole("button", { name: "Change source" }),
  );
  await waitFor(() =>
    expect(bodies).toEqual([
      { source: { type: "github", value: "acme/moved" } },
    ]),
  );
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  expect(screen.queryByRole("alertdialog")).toBeNull();
});

it("fills the marketplace's name and its new source into each command", async () => {
  useList();
  const { user, dialog, source, next } = await openChange("omp");
  // OMP can't follow a branch, so the dialog doesn't offer one.
  expect(
    within(dialog).getByText(
      "Use this when its repository moved. Its plugins stay installed.",
    ),
  ).toBeTruthy();
  await user.clear(source());
  await user.type(source(), "acme/moved");
  await next();
  expect(
    await screen.findByText(
      "omp plugin marketplace remove m && omp plugin marketplace add acme/moved",
    ),
  ).toBeTruthy();
  expect(screen.queryByText("This will edit:")).toBeNull();
});

it("says so when the source is the one it has now", async () => {
  useList();
  let sent = 0;
  server.use(
    http.put("/api/v1/tools/claude-code/marketplaces/m/source", () => {
      sent++;
      return HttpResponse.json(ok);
    }),
  );
  const { dialog, next } = await openChange("claude-code");
  await next();
  expect((await within(dialog).findByRole("alert")).textContent).toBe(
    "This is the source it has now.",
  );
  expect(screen.queryByRole("alertdialog")).toBeNull();
  expect(sent).toBe(0);
});

it("leaves out a branch the tool cannot move a marketplace to", async () => {
  server.use(
    http.get("/api/v1/tools/:tool/marketplaces", () =>
      HttpResponse.json([
        { ...marketplace, source: { ...marketplace.source, ref: "v1" } },
      ]),
    ),
  );
  const bodies: unknown[] = [];
  server.use(
    http.put("/api/v1/tools/omp/marketplaces/m/source", async ({ request }) => {
      bodies.push(await request.json());
      return HttpResponse.json(ok);
    }),
  );
  const { user, source, next } = await openChange("omp");
  await user.clear(source());
  await user.type(source(), "acme/moved");
  await next();
  await user.click(
    await screen.findByRole("button", { name: "Change source" }),
  );
  await waitFor(() =>
    expect(bodies).toEqual([
      { source: { type: "github", value: "acme/moved" } },
    ]),
  );
});

it("starts from an empty source when artio cannot read the one it has", async () => {
  server.use(
    http.get("/api/v1/tools/:tool/marketplaces", () =>
      HttpResponse.json([
        { ...marketplace, source: { type: "unknown", value: "npm:acme" } },
      ]),
    ),
  );
  const { dialog, source } = await openChange("claude-code");
  expect(source().value).toBe("");
  expect(
    within(dialog).getByRole("combobox", { name: "Type" }).textContent,
  ).toBe("GitHub repository");
});

it("offers a source change only where the tool can make one", async () => {
  useList();
  const user = userEvent.setup();
  renderTab(MarketplacesTable, "codex");
  const row = (await screen.findByText("m")).closest("tr") as HTMLElement;
  await user.click(within(row).getByRole("button", { name: "Actions for m" }));
  expect(await screen.findByRole("menuitem", { name: "Remove" })).toBeTruthy();
  expect(screen.queryByRole("menuitem", { name: "Change source" })).toBeNull();
});

function captureClaudeMoves() {
  const bodies: unknown[] = [];
  server.use(
    http.put(
      "/api/v1/tools/claude-code/marketplaces/m/source",
      async ({ request }) => {
        bodies.push(await request.json());
        return HttpResponse.json(ok);
      },
    ),
  );
  return bodies;
}

function useListAtRef(ref: string) {
  server.use(
    http.get("/api/v1/tools/:tool/marketplaces", () =>
      HttpResponse.json([
        { ...marketplace, source: { ...marketplace.source, ref } },
      ]),
    ),
  );
}

it("moves a Claude Code marketplace to a branch, naming it in the command", async () => {
  useList();
  const bodies = captureClaudeMoves();
  const { user, dialog, source, next } = await openChange("claude-code");
  await user.clear(source());
  await user.type(source(), "acme/moved");
  await user.type(
    within(dialog).getByLabelText("Branch, tag or commit (optional)"),
    "beta",
  );
  await next();
  const confirm = await screen.findByRole("alertdialog");
  expect(
    within(confirm).getByText("Move m in Claude Code to acme/moved at beta."),
  ).toBeTruthy();
  expect(
    within(confirm).getByText(
      "claude plugin marketplace add --scope user -- acme/moved#beta",
    ),
  ).toBeTruthy();
  await user.click(
    within(confirm).getByRole("button", { name: "Change source" }),
  );
  await waitFor(() =>
    expect(bodies).toEqual([
      { source: { type: "github", value: "acme/moved", ref: "beta" } },
    ]),
  );
});

it("moves a Claude Code marketplace to another branch of the same repository", async () => {
  useListAtRef("v1");
  const bodies = captureClaudeMoves();
  const { user, dialog, next } = await openChange("claude-code");
  const branch = within(dialog).getByLabelText(
    "Branch, tag or commit (optional)",
  ) as HTMLInputElement;
  expect(branch.value).toBe("v1");
  await user.clear(branch);
  await user.type(branch, "v2");
  await next();
  expect(within(dialog).queryByRole("alert")).toBeNull();
  expect(
    await screen.findByText("Move m in Claude Code to acme/market at v2."),
  ).toBeTruthy();
  await user.click(
    await screen.findByRole("button", { name: "Change source" }),
  );
  await waitFor(() =>
    expect(bodies).toEqual([
      { source: { type: "github", value: "acme/market", ref: "v2" } },
    ]),
  );
});

it("moves a Claude Code marketplace back to the default branch when the field is cleared", async () => {
  useListAtRef("v1");
  const bodies = captureClaudeMoves();
  const { user, dialog, next } = await openChange("claude-code");
  await user.clear(
    within(dialog).getByLabelText("Branch, tag or commit (optional)"),
  );
  await next();
  expect(
    await screen.findByText(
      "Move m in Claude Code to acme/market, on its default branch instead of v1.",
    ),
  ).toBeTruthy();
  await user.click(
    await screen.findByRole("button", { name: "Change source" }),
  );
  await waitFor(() =>
    expect(bodies).toEqual([
      { source: { type: "github", value: "acme/market" } },
    ]),
  );
});
