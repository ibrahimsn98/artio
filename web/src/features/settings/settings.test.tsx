import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { expect, it } from "vitest";
import { tools } from "@/test/fixtures";
import { renderWithClient } from "@/test/render";
import { server } from "@/test/server";
import { durationSchema, SettingsPage } from "./settings-form";

const saved = {
  path: "/home/u/.config/artio/settings.json",
  port: 7777,
  updateStaleAfter: "6h",
  commandTimeout: "2m",
  tools: {
    codex: { configDir: "/custom/codex", binary: "", disabled: true },
  },
};

// The real server leaves a disabled tool out of GET /tools.
const listed = tools.filter((t) => t.id !== "codex");

function useSettings() {
  const puts: unknown[] = [];
  const toolGets: string[] = [];
  server.use(
    http.get("/api/v1/settings", () => HttpResponse.json(saved)),
    http.get("/api/v1/tools", () => {
      toolGets.push("get");
      return HttpResponse.json(listed);
    }),
    http.put("/api/v1/settings", async ({ request }) => {
      const body = (await request.json()) as Record<string, unknown>;
      puts.push(body);
      return HttpResponse.json({ ...body, path: saved.path });
    }),
  );
  return { puts, toolGets };
}

it("settings validates durations", () => {
  for (const ok of ["6h", "2m", "1h30m", "1.5h", "500ms", "1.5s"]) {
    expect(durationSchema.safeParse(ok).success, ok).toBe(true);
  }
  for (const bad of [
    "abc",
    "",
    "6",
    "-1h",
    "1d",
    "h",
    "1h 30m",
    "0",
    "0s",
    "0h",
    "1h0",
    "0h0",
    "0.0s",
  ]) {
    expect(durationSchema.safeParse(bad).success, bad).toBe(false);
  }
});

it("shows the read-only path and binary help text", async () => {
  useSettings();
  renderWithClient(<SettingsPage />);
  const path = await screen.findByLabelText("Settings file");
  expect((path as HTMLInputElement).value).toBe(saved.path);
  expect((path as HTMLInputElement).readOnly).toBe(true);
  expect(
    await screen.findByText("artio runs this file for every Codex action."),
  ).toBeTruthy();
});

it("rejects an invalid duration and port without saving", async () => {
  const { puts } = useSettings();
  const user = userEvent.setup();
  renderWithClient(<SettingsPage />);
  const stale = await screen.findByLabelText("Update staleness");
  await user.clear(stale);
  await user.type(stale, "abc");
  const port = screen.getByLabelText("Port");
  await user.clear(port);
  await user.type(port, "70000");
  await user.click(screen.getByRole("button", { name: "Save" }));
  expect(
    await screen.findByText("Use a duration like 6h or 1h30m."),
  ).toBeTruthy();
  expect(await screen.findByText("Enter a port from 1 to 65535.")).toBeTruthy();
  expect(puts).toEqual([]);
});

it("a save with a changed port shows the restart banner", async () => {
  const { puts } = useSettings();
  const user = userEvent.setup();
  renderWithClient(<SettingsPage />);
  const port = await screen.findByLabelText("Port");
  await user.clear(port);
  await user.type(port, "8080");
  await user.click(screen.getByRole("button", { name: "Save" }));
  expect(
    await screen.findByText("Restart artio serve to use the new port."),
  ).toBeTruthy();
  // Toasts live in a global store, so one may linger from an earlier test.
  expect(await screen.findAllByText("Settings saved.")).not.toHaveLength(0);
  expect(puts).toHaveLength(1);
  const body = puts[0] as Record<string, unknown> & {
    tools: Record<string, unknown>;
  };
  expect(body.path).toBeUndefined();
  expect(body.port).toBe(8080);
  expect(body.updateStaleAfter).toBe("6h");
  expect(body.commandTimeout).toBe("2m");
  expect(body.tools.codex).toEqual({
    configDir: "/custom/codex",
    binary: "",
    disabled: true,
  });
  expect(Object.keys(body.tools).sort()).toEqual([
    "claude-code",
    "codex",
    "omp",
    "opencode",
    "pi",
  ]);
});

it("a save without a port change shows no banner but refreshes tools", async () => {
  const { puts, toolGets } = useSettings();
  const user = userEvent.setup();
  const { queryClient } = renderWithClient(<SettingsPage />);
  queryClient.setQueryData(["tool", "codex", "plugins"], []);
  queryClient.setQueryData(["updates"], { stale: false, items: [] });
  const timeout = await screen.findByLabelText("Command timeout");
  await waitFor(() => expect(toolGets).toHaveLength(1));
  await user.clear(timeout);
  await user.type(timeout, "5m");
  await user.click(screen.getByRole("button", { name: "Save" }));
  // Toasts live in a global store, so one may linger from an earlier test.
  expect(await screen.findAllByText("Settings saved.")).not.toHaveLength(0);
  await waitFor(() => expect(toolGets.length).toBeGreaterThan(1));
  expect(puts).toHaveLength(1);
  for (const key of [["tool", "codex", "plugins"], ["updates"]]) {
    await waitFor(() =>
      expect(queryClient.getQueryState(key)?.isInvalidated, key.join("/")).toBe(
        true,
      ),
    );
  }
  expect(
    screen.queryByText("Restart artio serve to use the new port."),
  ).toBeNull();
});

it("shows the server's error when saving fails", async () => {
  useSettings();
  server.use(
    http.put("/api/v1/settings", () =>
      HttpResponse.json(
        { title: "Bad", status: 422, detail: "binary not executable" },
        { status: 422 },
      ),
    ),
  );
  const user = userEvent.setup();
  renderWithClient(<SettingsPage />);
  await user.click(await screen.findByRole("button", { name: "Save" }));
  expect(
    (await screen.findAllByText("binary not executable")).length,
  ).toBeGreaterThan(0);
});

type SavedBody = { tools: Record<string, unknown> };

it("renders an override section for every tool, listed or not", async () => {
  useSettings();
  renderWithClient(<SettingsPage />);
  for (const name of ["Claude Code", "Codex", "OMP", "OpenCode", "Pi"]) {
    expect(await screen.findByText(`Disable ${name}`)).toBeTruthy();
  }
  const codexDir = screen.getByLabelText("Config directory", {
    selector: "#codex-configDir",
  }) as HTMLInputElement;
  expect(codexDir.value).toBe("/custom/codex");
});

it("a disabled tool keeps its override through an unrelated save and can be re-enabled", async () => {
  const { puts } = useSettings();
  const user = userEvent.setup();
  renderWithClient(<SettingsPage />);
  const timeout = await screen.findByLabelText("Command timeout");
  await user.clear(timeout);
  await user.type(timeout, "5m");
  await user.click(screen.getByRole("button", { name: "Save" }));
  await waitFor(() => expect(puts).toHaveLength(1));
  expect((puts[0] as SavedBody).tools.codex).toEqual({
    configDir: "/custom/codex",
    binary: "",
    disabled: true,
  });

  const disabled = screen.getByRole("switch", { name: "Disable Codex" });
  expect(disabled.getAttribute("aria-checked")).toBe("true");
  await user.click(disabled);
  await user.click(screen.getByRole("button", { name: "Save" }));
  await waitFor(() => expect(puts).toHaveLength(2));
  expect((puts[1] as SavedBody).tools.codex).toEqual({
    configDir: "/custom/codex",
    binary: "",
    disabled: false,
  });
});
