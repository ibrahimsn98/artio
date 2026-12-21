import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { delay, HttpResponse, http } from "msw";
import { useState } from "react";
import { expect, it } from "vitest";
import { api, unwrap } from "@/api/client";
import { useOpMutation } from "@/api/mutations";
import { ConfirmActionDialog } from "@/components/confirm-action-dialog";
import { server } from "@/test/server";

function Harness({
  command,
  file,
  fileAction,
  failWithNetwork,
}: {
  command?: string;
  file?: string;
  fileAction?: "edit" | "delete";
  failWithNetwork?: boolean;
}) {
  const [open, setOpen] = useState(true);
  const mutation = useOpMutation<void>({
    toolId: "claude-code",
    kind: "plugins",
    toolName: "Claude Code",
    mutationFn: async () => {
      if (failWithNetwork) throw new TypeError("Failed to fetch");
      return unwrap(
        await api.POST("/tools/{tool}/plugins/{id}/enable", {
          params: { path: { tool: "claude-code", id: "foo@m" } },
        }),
      );
    },
  });
  return (
    <>
      <p>{open ? "open" : "closed"}</p>
      <ConfirmActionDialog
        open={open}
        onOpenChange={setOpen}
        title="Enable foo"
        description="Enable foo@m."
        command={command}
        file={file}
        fileAction={fileAction}
        confirmLabel="Enable"
        mutation={mutation}
      />
    </>
  );
}

function renderHarness(props: Parameters<typeof Harness>[0] = {}) {
  render(
    <QueryClientProvider client={new QueryClient()}>
      <Harness {...props} />
    </QueryClientProvider>,
  );
}

it("shows problem detail on failure and prevents double submit", async () => {
  let calls = 0;
  server.use(
    http.post("/api/v1/tools/claude-code/plugins/foo%40m/enable", async () => {
      calls++;
      await delay(150);
      return HttpResponse.json(
        {
          type: "about:blank",
          title: "Command failed",
          status: 502,
          detail: "error: plugin foo@m not found in marketplace",
        },
        { status: 502 },
      );
    }),
  );
  const user = userEvent.setup();
  renderHarness({ command: "claude plugin enable --scope user -- foo@m" });
  const confirm = screen.getByRole("button", { name: "Enable" });
  await user.click(confirm);
  await user.click(confirm);
  const pending = await screen.findByRole("button", { name: /Running/ });
  expect((pending as HTMLButtonElement).disabled).toBe(true);
  // Escape cannot dismiss while the command runs.
  await user.keyboard("{Escape}");
  expect(screen.getByText("open")).toBeTruthy();
  const detail = await screen.findByText(
    "error: plugin foo@m not found in marketplace",
  );
  expect(detail.tagName).toBe("PRE");
  expect(screen.getByText("Command failed")).toBeTruthy();
  expect(calls).toBe(1);
  // Dialog stays open on failure.
  expect(screen.getByText("open")).toBeTruthy();
});

it("shows the message of a non-API error", async () => {
  const user = userEvent.setup();
  renderHarness({ failWithNetwork: true });
  await user.click(screen.getByRole("button", { name: "Enable" }));
  expect(await screen.findByText("Failed to fetch")).toBeTruthy();
});

it("closes on success", async () => {
  server.use(
    http.post("/api/v1/tools/claude-code/plugins/foo%40m/enable", () =>
      HttpResponse.json({
        commands: [],
        output: "",
        file: "",
        restartHint: false,
      }),
    ),
  );
  const user = userEvent.setup();
  renderHarness();
  await user.click(screen.getByRole("button", { name: "Enable" }));
  await waitFor(() => expect(screen.getByText("closed")).toBeTruthy());
});

it("shows what will run or edit, or neither", () => {
  renderHarness({ command: "claude plugin enable --scope user -- foo@m" });
  expect(screen.getByText("This will run:")).toBeTruthy();
  expect(
    screen.getByText("claude plugin enable --scope user -- foo@m").tagName,
  ).toBe("CODE");
});

it("shows the edited file for file-backed actions", () => {
  renderHarness({ file: "$HOME/.claude/skills/x" });
  expect(screen.getByText("This will edit:")).toBeTruthy();
  expect(screen.queryByText("This will run:")).toBeNull();
});

it("shows the edited file first when the command also edits one", () => {
  renderHarness({
    command: "claude plugin marketplace add --scope user -- o/moved",
    file: "$HOME/.claude/settings.json",
  });
  const edit = screen.getByText("This will edit:");
  const run = screen.getByText("Then it will run:");
  expect(
    edit.compareDocumentPosition(run) & Node.DOCUMENT_POSITION_FOLLOWING,
  ).toBeTruthy();
  expect(screen.getByText("$HOME/.claude/settings.json").tagName).toBe("CODE");
  expect(
    screen.getByText("claude plugin marketplace add --scope user -- o/moved")
      .tagName,
  ).toBe("CODE");
  expect(screen.queryByText("This will run:")).toBeNull();
});

it("says delete for a path the action deletes", () => {
  renderHarness({ file: "$HOME/.claude/skills/x", fileAction: "delete" });
  expect(screen.getByText("This will delete:")).toBeTruthy();
  expect(screen.queryByText("This will edit:")).toBeNull();
});

it("shows neither line without a command", () => {
  renderHarness();
  expect(screen.queryByText("This will run:")).toBeNull();
  expect(screen.queryByText("This will edit:")).toBeNull();
});
