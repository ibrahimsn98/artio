import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { expect, it, vi } from "vitest";
import { renderWithClient } from "@/test/render";
import { server } from "@/test/server";
import type { UpdateStatus } from "./columns";
import { UpdateAllButton } from "./update-all";

const item = (over: Partial<UpdateStatus>): UpdateStatus => ({
  tool: "claude-code",
  kind: "plugin",
  ref: "a@m",
  current: "1",
  latest: "2",
  state: "available",
  ...over,
});
const THREE = [
  item({ kind: "marketplace", ref: "m" }),
  item({}),
  item({ ref: "b@m" }),
  item({ tool: "codex", kind: "skill", ref: "pdf" }),
  item({ tool: "omp", kind: "skill", ref: "pdf" }),
];
const ok = { commands: [], output: "", file: "", restartHint: true };

// A report with items, updates that reply as given (done by default), and a
// record of what was asked of the server.
function useUpdates(
  items: UpdateStatus[],
  reply: (ref: string) => Response | Promise<Response> = () =>
    HttpResponse.json(ok),
) {
  const updated: string[] = [];
  const checked: unknown[] = [];
  const update = ({ params }: { params: Record<string, unknown> }) => {
    const ref = String(params.ref);
    updated.push(ref);
    return reply(ref);
  };
  server.use(
    http.get("/api/v1/updates", () =>
      HttpResponse.json({ stale: false, items }),
    ),
    http.post("/api/v1/tools/:tool/plugins/:ref/update", update),
    http.post("/api/v1/tools/:tool/skills/:ref/update", update),
    http.post("/api/v1/updates/check", async ({ request }) => {
      checked.push(await request.json());
      return HttpResponse.json({ stale: false, items: [] });
    }),
  );
  return { updated, checked };
}

async function openDialog() {
  const user = userEvent.setup();
  renderWithClient(<UpdateAllButton />);
  await user.click(await screen.findByRole("button", { name: "Update all" }));
  return { user, dialog: await screen.findByRole("alertdialog") };
}

const leaving = () => {
  const event = new Event("beforeunload", { cancelable: true });
  window.dispatchEvent(event);
  return event.defaultPrevented;
};

it("lists every command and runs nothing before the answer", async () => {
  const { updated } = useUpdates(THREE);
  const { user, dialog } = await openDialog();
  const rows = within(dialog).getAllByRole("listitem");
  expect(rows).toHaveLength(3);
  expect(
    within(rows[0] as HTMLElement).getByText(
      "claude plugin marketplace update -- m && claude plugin update --scope user -- a@m",
    ),
  ).toBeTruthy();
  expect(
    within(rows[2] as HTMLElement).getByText(
      "npx --yes skills@1 update -g pdf",
    ),
  ).toBeTruthy();
  expect(
    within(rows[0] as HTMLElement).getByText(
      "Claude Code · plugin, also updates m",
    ),
  ).toBeTruthy();
  expect(
    within(rows[2] as HTMLElement).getByText("Codex · skill, also for OMP"),
  ).toBeTruthy();

  await user.click(within(dialog).getByRole("button", { name: "Cancel" }));
  expect(screen.queryByRole("alertdialog")).toBeNull();
  expect(updated).toEqual([]);
});

it("runs them all, says how it went and checks the tools again", async () => {
  const { updated, checked } = useUpdates(THREE, (ref) =>
    ref === "b@m"
      ? HttpResponse.json(
          { title: "Command failed", status: 502, detail: "no network" },
          { status: 502 },
        )
      : HttpResponse.json(ok),
  );
  const { user, dialog } = await openDialog();
  await user.click(
    within(dialog).getByRole("button", { name: "Update 3 items" }),
  );
  expect(await within(dialog).findByText("2 updated, 1 failed.")).toBeTruthy();
  expect(updated).toEqual(["a@m", "b@m", "pdf"]);
  // The skill changed for OMP too.
  expect(
    within(dialog).getByText("Restart Claude Code, Codex and OMP to apply."),
  ).toBeTruthy();
  const failed = within(dialog).getAllByRole("listitem")[1] as HTMLElement;
  expect(within(failed).getByText("Failed")).toBeTruthy();
  expect(within(failed).getByText("no network")).toBeTruthy();
  await waitFor(() =>
    expect(checked).toEqual([{ tools: ["claude-code", "codex", "omp"] }]),
  );

  // Done: the list is empty now, but the outcome stays until it is closed.
  await waitFor(() =>
    expect(screen.queryByText("Checking for updates again…")).toBeNull(),
  );
  expect(within(dialog).getByText("2 updated, 1 failed.")).toBeTruthy();
  await user.click(within(dialog).getByRole("button", { name: "Close" }));
  expect(screen.queryByRole("alertdialog")).toBeNull();
  expect(screen.queryByRole("button", { name: "Update all" })).toBeNull();
});

it("can stop after the running update, and cannot be left before", async () => {
  let release: () => void = () => {};
  const gate = new Promise<void>((r) => {
    release = r;
  });
  const { updated } = useUpdates(THREE, async () => {
    await gate;
    return HttpResponse.json(ok);
  });
  const { user, dialog } = await openDialog();
  expect(leaving()).toBe(false);
  await user.click(
    within(dialog).getByRole("button", { name: "Update 3 items" }),
  );
  expect(await within(dialog).findByText("Updating 1 of 3: a@m")).toBeTruthy();
  expect(
    within(dialog).getByRole("progressbar").getAttribute("aria-valuenow"),
  ).toBe("0");
  await user.keyboard("{Escape}");
  expect(screen.getByRole("alertdialog")).toBeTruthy();
  expect(leaving()).toBe(true);

  await user.click(
    within(dialog).getByRole("button", { name: "Stop after this one" }),
  );
  expect(
    within(dialog).getByRole<HTMLButtonElement>("button", {
      name: "Stopping…",
    }).disabled,
  ).toBe(true);
  release();
  expect(await within(dialog).findByText("1 updated, 2 not run.")).toBeTruthy();
  expect(updated).toEqual(["a@m"]);
  await waitFor(() => expect(leaving()).toBe(false));
});

it("says so when the check afterwards fails", async () => {
  useUpdates(THREE);
  server.use(
    http.post("/api/v1/updates/check", () =>
      HttpResponse.json({ title: "Boom", status: 500 }, { status: 500 }),
    ),
  );
  const { user, dialog } = await openDialog();
  await user.click(
    within(dialog).getByRole("button", { name: "Update 3 items" }),
  );
  expect(
    await within(dialog).findByText("Couldn't check for updates again: Boom"),
  ).toBeTruthy();
  expect(within(dialog).getByText("3 updated.")).toBeTruthy();
});

it("is not offered for a single update, which has its own button", async () => {
  useUpdates([item({})]);
  const { queryClient } = renderWithClient(<UpdateAllButton />);
  await waitFor(() => {
    expect(queryClient.getQueryData(["updates"])).toBeTruthy();
    expect(queryClient.getQueryData(["tools"])).toBeTruthy();
  });
  expect(screen.queryByRole("button", { name: "Update all" })).toBeNull();
});

it("brings the first failure into view at the end", async () => {
  const shown: string[] = [];
  const scroll = vi
    .spyOn(Element.prototype, "scrollIntoView")
    .mockImplementation(function (this: Element) {
      shown.push(this.textContent ?? "");
    });
  useUpdates(THREE, (ref) =>
    ref === "a@m"
      ? HttpResponse.json({ title: "Nope", status: 400 }, { status: 400 })
      : HttpResponse.json(ok),
  );
  const { user, dialog } = await openDialog();
  await user.click(
    within(dialog).getByRole("button", { name: "Update 3 items" }),
  );
  await within(dialog).findByText("2 updated, 1 failed.");
  await waitFor(() => expect(shown.at(-1)).toMatch(/a@m/));
  scroll.mockRestore();
});

it("keeps the keyboard focus inside, and gives it back at the end", async () => {
  useUpdates(THREE);
  // Nothing new in the report, so the button it came from is still there.
  server.use(
    http.post("/api/v1/updates/check", () =>
      HttpResponse.json({ stale: false, items: THREE }),
    ),
  );
  const { user, dialog } = await openDialog();
  const button = (name: string) => within(dialog).getByRole("button", { name });
  await waitFor(() => expect(document.activeElement).toBe(button("Cancel")));
  await user.click(button("Update 3 items"));
  await within(dialog).findByText("3 updated.");
  await waitFor(() => expect(document.activeElement).toBe(button("Close")));
  await user.keyboard("{Enter}");
  expect(screen.queryByRole("alertdialog")).toBeNull();
  await waitFor(() =>
    expect(document.activeElement).toBe(
      screen.getByRole("button", { name: "Update all" }),
    ),
  );
});
