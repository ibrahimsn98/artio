import { expect, it } from "vitest";
import { shortRevision } from "./revision";

it("shortens a 40-char SHA to 12 characters", () => {
  expect(shortRevision("0123456789abcdef0123456789abcdef01234567")).toBe(
    "0123456789ab",
  );
});

it("shortens a 64-char hash to 12 characters", () => {
  expect(shortRevision("A".repeat(10) + "b".repeat(54))).toBe("AAAAAAAAAAbb");
});

it("leaves a 12-char hex unchanged", () => {
  expect(shortRevision("0123456789ab")).toBe("0123456789ab");
});

it("leaves non-hash values unchanged", () => {
  expect(shortRevision("1.2.0")).toBe("1.2.0");
  expect(shortRevision("unknown")).toBe("unknown");
  expect(shortRevision("")).toBe("");
  expect(shortRevision("v0123456789abcdef0123")).toBe("v0123456789abcdef0123");
});
