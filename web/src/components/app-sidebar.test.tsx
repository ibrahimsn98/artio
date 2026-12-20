import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { expect, it } from "vitest";
import { App } from "@/app";
import { tools } from "@/test/fixtures";
import { server } from "@/test/server";

it("sidebar lists tools and dims undetected", async () => {
  const codex = tools.find((t) => t.id === "codex");
  if (!codex) throw new Error("fixture missing");
  server.use(
    http.get("/api/v1/tools", () =>
      HttpResponse.json(
        tools.map((t) =>
          t.id === "codex"
            ? {
                ...t,
                detected: false,
                configDir: "/Users/x/.codex",
                displayDir: "~/.codex",
              }
            : t,
        ),
      ),
    ),
    http.get("/api/v1/updates", () =>
      HttpResponse.json({
        stale: false,
        items: [
          { tool: "claude-code", state: "available" },
          { tool: "claude-code", state: "available" },
          { tool: "pi", state: "available" },
          { tool: "codex", state: "up-to-date" },
        ],
      }),
    ),
  );
  render(<App initialPath="/" />);
  const nav = await screen.findByRole("navigation");
  const claude = await within(nav).findByRole("link", { name: "Claude Code" });
  expect(claude.getAttribute("href")).toBe("/tools/claude-code/plugins");
  const pi = within(nav).getByRole("link", { name: "Pi" });
  expect(pi.getAttribute("href")).toBe("/tools/pi/plugins");
  expect(within(nav).getByRole("link", { name: /Overview/ })).toBeTruthy();
  expect(within(nav).getByRole("link", { name: /Settings/ })).toBeTruthy();
  expect(within(nav).getByRole("link", { name: /Updates/ })).toBeTruthy();
  const badgeOf = (link: HTMLElement) =>
    link.closest("li")?.querySelector("[data-slot=sidebar-menu-badge]")
      ?.textContent;
  await waitFor(() => expect(badgeOf(claude)).toBe("2 updates"));
  expect(badgeOf(pi)).toBe("1 update");
  expect(badgeOf(within(nav).getByRole("link", { name: "Codex" }))).toBe(
    undefined,
  );
  expect(badgeOf(within(nav).getByRole("link", { name: "Updates" }))).toBe(
    "3 updates",
  );

  const dimmed = within(nav).getByRole("link", { name: "Codex" });
  expect(dimmed.className).toContain("text-muted-foreground");
  await userEvent.hover(dimmed);
  const tip = await screen.findByRole("tooltip");
  expect(tip.textContent).toBe("Codex not found at ~/.codex.");
  expect(within(tip).getByTitle("/Users/x/.codex").textContent).toBe(
    "Codex not found at ~/.codex.",
  );
});
