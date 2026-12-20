import { render, screen } from "@testing-library/react";
import { expect, it } from "vitest";
import { StatusBadge } from "./status-badge";

it.each([
  ["available", "Update available"],
  ["up-to-date", "Up to date"],
  ["unknown", "Unknown"],
  ["error", "Check failed"],
] as const)("says %s in words", (state, text) => {
  render(<StatusBadge state={state} />);
  expect(screen.getByText(text)).toBeTruthy();
});

it("takes other words for the same state", () => {
  render(<StatusBadge state="available">3 updates</StatusBadge>);
  expect(screen.getByText("3 updates")).toBeTruthy();
  expect(screen.queryByText("Update available")).toBeNull();
});
