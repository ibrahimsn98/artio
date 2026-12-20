import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { expect, it } from "vitest";
import { tools } from "@/test/fixtures";
import { renderWithClient } from "@/test/render";
import { server } from "@/test/server";
import { SettingsPage } from "./settings-form";
import { durationSchema, folderSchema, programSchema } from "./settings-schema";

const saved = {
  path: "/home/u/.config/artio/settings.json",
  port: 7777,
  updateStaleAfter: "6h",
  commandTimeout: "2m",
  tools: {
    codex: { configDir: "/custom/codex", binary: "", disabled: true },
    pi: { configDir: "", binary: "/opt/pi", disabled: false },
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

it("takes a full folder path, or none", () => {
  for (const ok of ["", "/Users/me/.codex"]) {
    expect(folderSchema.safeParse(ok).success, ok).toBe(true);
  }
  for (const bad of ["~/.codex", ".codex", "code/.codex"]) {
    expect(folderSchema.safeParse(bad).success, bad).toBe(false);
  }
});

it("takes a program by its full path or its name, or none", () => {
  for (const ok of ["", "/opt/bin/codex", "codex-beta"]) {
    expect(programSchema.safeParse(ok).success, ok).toBe(true);
  }
  for (const bad of ["~/bin/codex", "./codex", "bin/codex"]) {
    expect(programSchema.safeParse(bad).success, bad).toBe(false);
  }
});

const section = (name: string) =>
  screen.findByRole("button", { name: new RegExp(`^${name} `) });

const field = (label: string) =>
  screen.getByLabelText(label) as HTMLInputElement;

it("says where the settings are saved", async () => {
  useSettings();
  renderWithClient(<SettingsPage />);
  expect(await screen.findByText(`Saved in ${saved.path}`)).toBeTruthy();
});

it("lists every tool with its state, closed until one is opened", async () => {
  useSettings();
  server.use(
    http.get("/api/v1/tools", () =>
      HttpResponse.json(
        listed.map((t) => (t.id === "omp" ? { ...t, detected: false } : t)),
      ),
    ),
  );
  const user = userEvent.setup();
  renderWithClient(<SettingsPage />);
  for (const [name, state] of [
    ["Claude Code", "~/.claude"],
    ["Codex", "Off"],
    ["OMP", "Not found"],
    ["OpenCode", "~/.config/opencode"],
    ["Pi", "~/.pi/agent"],
  ] as const) {
    const button = await section(name);
    expect(within(button).getByText(state), name).toBeTruthy();
    expect(button.getAttribute("aria-expanded")).toBe("false");
  }
  expect(screen.queryByLabelText("Config directory")).toBeNull();

  await user.click(await section("Codex"));
  expect(field("Config directory").value).toBe("/custom/codex");
  expect(
    screen
      .getByRole("switch", { name: "Manage Codex with artio" })
      .getAttribute("aria-checked"),
  ).toBe("false");
});

it("opens the tool that a link names", async () => {
  useSettings();
  renderWithClient(<SettingsPage tool="pi" />);
  expect((await section("Pi")).getAttribute("aria-expanded")).toBe("true");
  expect(field("Program path").value).toBe("/opt/pi");
  expect((await section("Codex")).getAttribute("aria-expanded")).toBe("false");
});

it("offers to save or discard only while there is something to save", async () => {
  const { puts } = useSettings();
  const user = userEvent.setup();
  renderWithClient(<SettingsPage />);
  const port = (await screen.findByLabelText("Port")) as HTMLInputElement;
  expect(screen.queryByRole("button", { name: "Save" })).toBeNull();

  await user.clear(port);
  await user.type(port, "8080");
  expect(screen.getByText("Unsaved changes")).toBeTruthy();
  await user.click(screen.getByRole("button", { name: "Discard" }));
  expect(port.value).toBe("7777");
  expect(screen.queryByRole("button", { name: "Save" })).toBeNull();
  // The button is gone, but the keyboard is still at the form.
  const form = screen.getByRole("form", { name: "Settings" });
  expect(document.activeElement).toBe(form);

  await user.clear(port);
  await user.type(port, "8080");
  await user.click(screen.getByRole("button", { name: "Save" }));
  await waitFor(() =>
    expect(screen.queryByRole("button", { name: "Save" })).toBeNull(),
  );
  expect(puts).toHaveLength(1);
  expect(document.activeElement).toBe(form);
});

it("opens a closed section that has a mistake, and goes to it", async () => {
  const { puts } = useSettings();
  const user = userEvent.setup();
  renderWithClient(<SettingsPage />);
  await user.click(await section("Pi"));
  await user.clear(field("Program path"));
  await user.type(field("Program path"), "~/bin/pi");
  await user.click(await section("Pi"));
  expect(screen.queryByLabelText("Program path")).toBeNull();

  await user.click(screen.getByRole("button", { name: "Save" }));
  expect(
    await screen.findByText(
      "Enter a full path that starts with /, or just the program's name.",
    ),
  ).toBeTruthy();
  await waitFor(() =>
    expect(document.activeElement).toBe(field("Program path")),
  );
  expect(puts).toEqual([]);
});

it("rejects an invalid duration and port without saving", async () => {
  const { puts } = useSettings();
  const user = userEvent.setup();
  renderWithClient(<SettingsPage />);
  const stale = await screen.findByLabelText("Check for updates again after");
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
  const timeout = await screen.findByLabelText("Stop a command after");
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
  await user.type(await screen.findByLabelText("Port"), "{Backspace}");
  await user.click(screen.getByRole("button", { name: "Save" }));
  expect((await screen.findByRole("alert")).textContent).toBe(
    "binary not executable",
  );
  // Nothing was saved, so it can be tried again.
  expect(screen.getByRole("button", { name: "Save" })).toBeTruthy();
});

type SavedBody = { tools: Record<string, unknown> };

it("turns one tool off, and keeps every other tool's values", async () => {
  const { puts } = useSettings();
  const user = userEvent.setup();
  renderWithClient(<SettingsPage />);
  await user.click(await section("OMP"));
  const managed = screen.getByRole("switch", {
    name: "Manage OMP with artio",
  });
  expect(managed.getAttribute("aria-checked")).toBe("true");
  await user.click(managed);
  await user.click(screen.getByRole("button", { name: "Save" }));
  await waitFor(() => expect(puts).toHaveLength(1));
  const untouched = { configDir: "", binary: "", disabled: false };
  expect((puts[0] as SavedBody).tools).toEqual({
    ...saved.tools,
    "claude-code": untouched,
    omp: { ...untouched, disabled: true },
    opencode: untouched,
  });
});

it("a tool that is off keeps its folder, and can be turned on again", async () => {
  const { puts } = useSettings();
  const user = userEvent.setup();
  renderWithClient(<SettingsPage tool="codex" />);
  await section("Codex");
  await user.click(
    screen.getByRole("switch", { name: "Manage Codex with artio" }),
  );
  await user.click(screen.getByRole("button", { name: "Save" }));
  await waitFor(() => expect(puts).toHaveLength(1));
  expect((puts[0] as SavedBody).tools.codex).toEqual({
    configDir: "/custom/codex",
    binary: "",
    disabled: false,
  });
});
