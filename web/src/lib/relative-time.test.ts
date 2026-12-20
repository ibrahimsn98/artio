import { expect, it } from "vitest";
import { relativeTime } from "./relative-time";

const now = Date.parse("2026-12-20T12:00:00Z");
const ago = (seconds: number) => new Date(now - seconds * 1000).toISOString();
const MINUTE = 60;
const HOUR = 60 * MINUTE;
const DAY = 24 * HOUR;

it.each([
  [ago(0), "just now"],
  [ago(59), "just now"],
  [ago(MINUTE), "1 minute ago"],
  [ago(5 * MINUTE + 59), "5 minutes ago"],
  [ago(HOUR - 1), "59 minutes ago"],
  [ago(HOUR), "1 hour ago"],
  [ago(DAY - 1), "23 hours ago"],
  [ago(DAY), "yesterday"],
  [ago(5 * DAY), "5 days ago"],
  [ago(30 * DAY - 1), "29 days ago"],
  [ago(30 * DAY), "last month"],
  [ago(90 * DAY), "3 months ago"],
  [ago(365 * DAY), "last year"],
  [ago(800 * DAY), "2 years ago"],
  // A clock that runs a little ahead is no reason to speak of the future.
  [ago(-30), "just now"],
])("%s reads as %s", (at, text) => {
  expect(relativeTime(at, now)).toBe(text);
});
