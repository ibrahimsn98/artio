import { describe, expect, it } from "vitest";
import { toolById } from "@/test/fixtures";
import {
  commandFor,
  kindLabel,
  landingTab,
  supports,
  targetFor,
} from "./capabilities";

describe("capabilities", () => {
  const claude = toolById("claude-code");
  const pi = toolById("pi");

  it("supports follows the capability list", () => {
    expect(supports(claude, "plugins", "enable")).toBe(true);
    expect(supports(claude, "mcp", "enable")).toBe(false);
    expect(supports(claude, "mcp", "disable")).toBe(false);
    // Pi has no marketplace capabilities at all.
    expect(supports(pi, "marketplaces", "list")).toBe(false);
    expect(supports(pi, "plugins", "list")).toBe(true);
  });

  it("commandFor fills <id>", () => {
    expect(commandFor(claude, "plugins", "enable", { id: "foo@m" })).toBe(
      "claude plugin enable --scope user -- foo@m",
    );
  });

  it("commandFor fills <name> and <source>, leaving $HOME", () => {
    expect(commandFor(claude, "mcp", "remove", { name: "x" })).toBe(
      "claude mcp remove --scope user -- x",
    );
    expect(commandFor(claude, "marketplaces", "add", { source: "o/r" })).toBe(
      "claude plugin marketplace add --scope user -- o/r",
    );
    expect(commandFor(claude, "skills", "remove", { name: "s" })).toBe(
      "$HOME/.claude/skills/s",
    );
  });

  it("commandFor leaves unfilled placeholders and returns undefined when unsupported", () => {
    expect(commandFor(claude, "plugins", "enable", {})).toBe(
      "claude plugin enable --scope user -- <id>",
    );
    expect(commandFor(claude, "mcp", "enable", { name: "x" })).toBeUndefined();
    expect(commandFor(claude, "skills", "list", {})).toBeUndefined();
  });

  it("kindLabel gives user-facing labels", () => {
    expect(kindLabel("mcp")).toBe("MCP servers");
    expect(kindLabel("marketplaces")).toBe("marketplaces");
  });

  it("targetFor reports a command for cli and a file for file-backed actions", () => {
    expect(targetFor(claude, "plugins", "enable", { id: "foo@m" })).toEqual({
      command: "claude plugin enable --scope user -- foo@m",
    });
    expect(targetFor(claude, "skills", "remove", { name: "x" })).toEqual({
      file: "$HOME/.claude/skills/x",
    });
    expect(targetFor(pi, "marketplaces", "add", { source: "x" })).toEqual({});
  });

  it("landingTab prefers plugins, else the first listable tab", () => {
    expect(landingTab(claude)).toBe("plugins");
    const noPlugins = {
      ...claude,
      capabilities: claude.capabilities.filter((c) => c.kind !== "plugin"),
    };
    expect(landingTab(noPlugins)).toBe("marketplaces");
  });
});
