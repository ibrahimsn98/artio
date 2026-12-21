import { describe, expect, it } from "vitest";
import { toolById } from "@/test/fixtures";
import {
  commandFor,
  kindLabel,
  landingTab,
  supports,
  takesRef,
  targetFor,
} from "./capabilities";

describe("capabilities", () => {
  const claude = toolById("claude-code");
  const pi = toolById("pi");
  const codex = toolById("codex");

  it("supports follows the capability list", () => {
    expect(supports(claude, "plugins", "enable")).toBe(true);
    expect(supports(claude, "mcp", "enable")).toBe(false);
    expect(supports(claude, "mcp", "disable")).toBe(false);
    // Pi has no marketplace capabilities at all.
    expect(supports(pi, "marketplaces", "list")).toBe(false);
    expect(supports(pi, "plugins", "list")).toBe(true);
  });

  it("commandFor fills <id>, <name> and <source> from one argument", () => {
    expect(commandFor(claude, "plugins", "enable", "foo@m")).toBe(
      "claude plugin enable --scope user -- foo@m",
    );
    expect(commandFor(claude, "mcp", "remove", "x")).toBe(
      "claude mcp remove --scope user -- x",
    );
    expect(commandFor(claude, "marketplaces", "add", "o/r")).toBe(
      "claude plugin marketplace add --scope user -- o/r",
    );
    expect(commandFor(claude, "skills", "remove", "s")).toBe(
      "$HOME/.claude/skills/s",
    );
  });

  it("commandFor fills pi's <source>", () => {
    expect(commandFor(pi, "plugins", "remove", "npm:foo")).toBe(
      "pi remove npm:foo",
    );
    expect(commandFor(pi, "plugins", "update", "npm:foo")).toBe(
      "pi update npm:foo",
    );
  });

  it("commandFor fills <marketplace> from after the last @", () => {
    expect(commandFor(codex, "plugins", "update", "foo@mkt")).toBe(
      "codex plugin marketplace upgrade -- mkt (Git marketplaces only) && codex plugin add -- foo@mkt",
    );
    expect(commandFor(codex, "plugins", "update", "bare")).toBe(
      "codex plugin marketplace upgrade -- bare (Git marketplaces only) && codex plugin add -- bare",
    );
  });

  it("commandFor fills or drops the optional --ref group", () => {
    expect(commandFor(codex, "marketplaces", "add", "o/r", { ref: "v1" })).toBe(
      "codex plugin marketplace add --ref=v1 -- o/r",
    );
    expect(commandFor(codex, "marketplaces", "add", "o/r")).toBe(
      "codex plugin marketplace add -- o/r",
    );
    expect(commandFor(codex, "marketplaces", "add", "o/r", { ref: "" })).toBe(
      "codex plugin marketplace add -- o/r",
    );
  });

  it("commandFor fills a ref suffix with no space before it", () => {
    expect(
      commandFor(claude, "marketplaces", "add", "o/r", { ref: "beta" }),
    ).toBe("claude plugin marketplace add --scope user -- o/r#beta");
    expect(commandFor(claude, "marketplaces", "add", "o/r")).toBe(
      "claude plugin marketplace add --scope user -- o/r",
    );
    expect(
      commandFor(claude, "marketplaces", "edit", "o/r", { ref: "v2" }),
    ).toBe("claude plugin marketplace add --scope user -- o/r#v2");
  });

  it("commandFor inserts values literally, in one pass", () => {
    // String replacements would expand $' and $& as patterns.
    expect(commandFor(pi, "plugins", "add", "git:host/a$'b")).toBe(
      "pi install git:host/a$'b",
    );
    expect(commandFor(pi, "plugins", "add", "npm:x$&y")).toBe(
      "pi install npm:x$&y",
    );
    expect(
      commandFor(codex, "marketplaces", "add", "o/r", { ref: "v$&1" }),
    ).toBe("codex plugin marketplace add --ref=v$&1 -- o/r");
    // A value is never scanned for placeholders again.
    expect(commandFor(codex, "plugins", "update", "x<marketplace>@m")).toBe(
      "codex plugin marketplace upgrade -- m (Git marketplaces only) && codex plugin add -- x<marketplace>@m",
    );
    expect(
      commandFor(codex, "marketplaces", "add", "<ref>", { ref: "v1" }),
    ).toBe("codex plugin marketplace add --ref=v1 -- <ref>");
  });

  it("commandFor fills <name> from its own option when given", () => {
    const omp = toolById("omp");
    expect(
      commandFor(omp, "marketplaces", "edit", "o/moved", { name: "m" }),
    ).toBe(
      "omp plugin marketplace remove m && omp plugin marketplace add o/moved",
    );
  });

  it("commandFor returns undefined when unsupported", () => {
    expect(commandFor(claude, "mcp", "enable", "x")).toBeUndefined();
    expect(commandFor(claude, "skills", "list", "x")).toBeUndefined();
  });

  it("takesRef reads the command of the action asked about", () => {
    expect(takesRef(codex)).toBe(true);
    expect(takesRef(claude)).toBe(true);
    expect(takesRef(claude, "edit")).toBe(true);
    expect(takesRef(toolById("omp"), "edit")).toBe(false);
    // A tool that adds at a branch need not move to one.
    const moves = {
      ...codex,
      capabilities: [
        ...codex.capabilities,
        {
          kind: "marketplace" as const,
          action: "edit" as const,
          supported: true,
          via: "cli" as const,
          command: "codex plugin marketplace move -- <name> <source>",
        },
      ],
    };
    expect(takesRef(moves, "add")).toBe(true);
    expect(takesRef(moves, "edit")).toBe(false);
  });

  it("kindLabel gives user-facing labels", () => {
    expect(kindLabel("mcp")).toBe("MCP servers");
    expect(kindLabel("marketplaces")).toBe("marketplaces");
  });

  it("targetFor reports a command for cli and a file for file-backed actions", () => {
    expect(targetFor(claude, "plugins", "enable", "foo@m")).toEqual({
      command: "claude plugin enable --scope user -- foo@m",
    });
    expect(targetFor(claude, "skills", "remove", "x")).toEqual({
      file: "$HOME/.claude/skills/x",
    });
    expect(targetFor(pi, "marketplaces", "add", "x")).toEqual({});
  });

  it("targetFor reports both for a cli action that also edits a file", () => {
    expect(
      targetFor(claude, "marketplaces", "edit", "o/moved", { name: "m" }),
    ).toEqual({
      command: "claude plugin marketplace add --scope user -- o/moved",
      file: "$HOME/.claude/settings.json",
    });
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
