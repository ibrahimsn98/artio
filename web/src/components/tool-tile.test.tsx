import { render, screen } from "@testing-library/react";
import { expect, it } from "vitest";
import { TOOL_IDS } from "@/lib/tool-names";
import { ToolTile } from "./tool-tile";

it("is hidden from screen readers, since the name is next to it", () => {
  render(<ToolTile id="codex" />);
  expect(screen.getByText("Cx").getAttribute("aria-hidden")).toBe("true");
});

it("tells every tool apart by its letters", () => {
  const { container } = render(
    TOOL_IDS.map((id) => <ToolTile key={id} id={id} />),
  );
  const letters = Array.from(container.children, (tile) => tile.textContent);
  expect(new Set(letters).size).toBe(TOOL_IDS.length);
});
