import { expect, it } from "vitest";
import { count } from "./plural";

it.each([
  [0, "0 plugins"],
  [1, "1 plugin"],
  [2, "2 plugins"],
])("counts %i", (n, text) => {
  expect(count(n, "plugin")).toBe(text);
});
