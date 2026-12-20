import { act, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { expect, it, vi } from "vitest";
import { UNAUTHORIZED_EVENT } from "@/api/client";
import { SessionGate } from "@/components/session-gate";

function renderSignedOut() {
  render(
    <SessionGate>
      <p>the app</p>
    </SessionGate>,
  );
  expect(screen.getByText("the app")).toBeTruthy();
  act(() => {
    window.dispatchEvent(new Event(UNAUTHORIZED_EVENT));
  });
}

it("replaces the app with how to get a new link", () => {
  renderSignedOut();
  expect(screen.queryByText("the app")).toBeNull();
  expect(screen.getByRole("alert").textContent).toContain("signed out");
  const page = screen.getByRole("main");
  // A login link works once, so the way back is a restart, not the old link.
  expect(page.textContent).toContain("works once");
  expect(page.textContent).toContain("Ctrl-C");
  expect(page.textContent).toContain("artio serve");
  expect(page.textContent).not.toMatch(/re-open/i);
});

it("copies the command", async () => {
  const user = userEvent.setup();
  renderSignedOut();
  await user.click(screen.getByRole("button", { name: "Copy command" }));
  expect(await navigator.clipboard.readText()).toBe("artio serve");
  expect(await screen.findByText("Copied")).toBeTruthy();
});

it("says nothing was copied when the browser refuses", async () => {
  const user = userEvent.setup();
  renderSignedOut();
  vi.spyOn(navigator.clipboard, "writeText").mockRejectedValue(
    new Error("denied"),
  );
  await user.click(screen.getByRole("button", { name: "Copy command" }));
  expect(await screen.findByText("Couldn't copy")).toBeTruthy();
  expect(screen.queryByText("Copied")).toBeNull();
});
