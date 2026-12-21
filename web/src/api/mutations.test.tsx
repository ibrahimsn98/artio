import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { renderHook, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { toast } from "sonner";
import { afterEach, describe, expect, it, vi } from "vitest";
import { useOpMutation } from "./mutations";

const result = (restartHint: boolean, output = "", notes?: string[]) => ({
  commands: [],
  output,
  file: "",
  restartHint,
  notes,
});

function setup(
  kind: "plugins" | "mcp",
  restartHint: boolean,
  output = "",
  notes?: string[],
) {
  const qc = new QueryClient();
  const spy = vi.spyOn(qc, "invalidateQueries");
  const wrapper = ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={qc}>{children}</QueryClientProvider>
  );
  const hook = renderHook(
    () =>
      useOpMutation<string>({
        toolId: "claude-code",
        kind,
        toolName: "Claude Code",
        mutationFn: async () => result(restartHint, output, notes),
      }),
    { wrapper },
  );
  return { spy, hook };
}

afterEach(() => vi.restoreAllMocks());

describe("useOpMutation", () => {
  it("invalidates resource and updates on success", async () => {
    const success = vi.spyOn(toast, "success");
    const { spy, hook } = setup("plugins", true);
    hook.result.current.mutate("x");
    await waitFor(() => expect(hook.result.current.isSuccess).toBe(true));
    const keys = spy.mock.calls.map((c) => c[0]?.queryKey);
    expect(keys).toContainEqual(["tool", "claude-code", "plugins"]);
    expect(keys).toContainEqual(["tool", "claude-code", "catalog"]);
    expect(keys).toContainEqual(["updates"]);
    expect(success).toHaveBeenCalledWith("Restart Claude Code to apply.");
  });

  it("skips catalog for non-plugin kinds and omits restart text without hint", async () => {
    const success = vi.spyOn(toast, "success");
    const { spy, hook } = setup("mcp", false);
    hook.result.current.mutate("x");
    await waitFor(() => expect(hook.result.current.isSuccess).toBe(true));
    const keys = spy.mock.calls.map((c) => c[0]?.queryKey);
    expect(keys).not.toContainEqual(["tool", "claude-code", "catalog"]);
    expect(keys).toContainEqual(["tool", "claude-code", "mcp"]);
    expect(success).not.toHaveBeenCalledWith("Restart Claude Code to apply.");
  });

  it("shows the end of the command's output under the toast", async () => {
    const success = vi.spyOn(toast, "success");
    const output =
      "Fetching...\nResolving\n\u001b[32mfoo@m is already at the latest version\u001b[0m\nDone in 2s\n";
    const { hook } = setup("plugins", true, output);
    hook.result.current.mutate("x");
    await waitFor(() => expect(hook.result.current.isSuccess).toBe(true));
    expect(success).toHaveBeenCalledWith(
      "Restart Claude Code to apply.",
      expect.objectContaining({
        description:
          "Resolving\nfoo@m is already at the latest version\nDone in 2s",
      }),
    );
  });

  it("shows artio's notes first, then the command's output", async () => {
    const success = vi.spyOn(toast, "success");
    const { hook } = setup("plugins", true, "Added.\n", [
      "Auto-update is off now.",
      "Second note.",
    ]);
    hook.result.current.mutate("x");
    await waitFor(() => expect(hook.result.current.isSuccess).toBe(true));
    expect(success).toHaveBeenCalledWith(
      "Restart Claude Code to apply.",
      expect.objectContaining({
        description: "Auto-update is off now.\nSecond note.\n\nAdded.",
      }),
    );
  });

  it("shows notes even when the command printed nothing", async () => {
    const success = vi.spyOn(toast, "success");
    const { hook } = setup("mcp", false, "", ["Only a note."]);
    hook.result.current.mutate("x");
    await waitFor(() => expect(hook.result.current.isSuccess).toBe(true));
    expect(success).toHaveBeenCalledWith(
      "Done.",
      expect.objectContaining({ description: "Only a note." }),
    );
  });
});
