import { describe, expect, it } from "vitest";
import { outputTail } from "./output";

describe("outputTail", () => {
  it("keeps the last three non-empty lines", () => {
    expect(outputTail("a\nb\n\nc\nd\n\n")).toBe("b\nc\nd");
    expect(outputTail("")).toBe("");
    expect(outputTail(" \n\t\n")).toBe("");
  });

  it("drops terminal escapes and control characters", () => {
    expect(outputTail("\u001b[1;31mred\u001b[0m and \u0007bell")).toBe(
      "red and bell",
    );
    expect(outputTail("title\u001b]0;evil\u0007 kept")).toBe("title kept");
    expect(outputTail("a‮b⁦c")).toBe("abc");
  });

  it("keeps what a carriage return left on a line", () => {
    expect(outputTail("10%\r50%\r100%\r\nok\r\n")).toBe("100%\nok");
  });

  it("caps the length, keeping the end", () => {
    const tail = outputTail("x".repeat(500));
    expect(tail.length).toBe(300);
    expect(tail.startsWith("…")).toBe(true);
  });
});
