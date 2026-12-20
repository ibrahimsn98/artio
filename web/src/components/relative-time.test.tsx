import { act, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { RelativeTime } from "./relative-time";

beforeEach(() => {
  vi.useFakeTimers({ now: Date.parse("2026-12-20T12:00:00Z") });
});
afterEach(() => {
  vi.useRealTimers();
});

const at = "2026-12-20T11:55:00Z";

it("keeps the exact time within reach", () => {
  render(<RelativeTime value={at} />);
  const time = screen.getByText("5 minutes ago");
  expect(time.getAttribute("datetime")).toBe(at);
  expect(time.title).toBe(new Date(at).toLocaleString());
});

it("stays right while the page is open", () => {
  render(<RelativeTime value={at} />);
  act(() => vi.advanceTimersByTime(10 * 60_000));
  expect(screen.getByText("15 minutes ago")).toBeTruthy();
});
