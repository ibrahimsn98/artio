import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { expect, it } from "vitest";
import { renderTab } from "@/test/render";
import { server } from "@/test/server";
import { marketplaceSourceSchema } from "./add-marketplace-dialog";
import { MarketplacesTable } from "./marketplaces-table";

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
  expect(await within(dialog).findByText("want owner/repo")).toBeTruthy();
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

it("type select offers github, git, url and local only", async () => {
  useList();
  const user = userEvent.setup();
  renderTab(MarketplacesTable, "claude-code");
  await user.click(
    await screen.findByRole("button", { name: "Add marketplace" }),
  );
  await user.click(await screen.findByRole("combobox", { name: "Type" }));
  const names = screen.getAllByRole("option").map((o) => o.textContent);
  expect(names).toEqual(["github", "git", "url", "local"]);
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
