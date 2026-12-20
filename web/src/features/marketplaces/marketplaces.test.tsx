import { screen, waitFor, within } from "@testing-library/react";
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
  const { dialog } = await openAdd("claude-code");
  expect(dialog.queryByLabelText(/Branch/)).toBeNull();
});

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
