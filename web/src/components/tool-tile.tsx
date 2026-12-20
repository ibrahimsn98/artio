import type { components } from "@/api/schema";
import { TOOL_TILES } from "@/lib/tool-names";
import { cn } from "@/lib/utils";

type ToolId = components["schemas"]["ToolId"];

// A tool's mark: its letters on its color. Decorative: put the name next to it.
export function ToolTile({
  id,
  size = "sm",
  className,
}: {
  id: ToolId;
  size?: "sm" | "lg";
  className?: string;
}) {
  const { letters, color } = TOOL_TILES[id];
  return (
    <span
      aria-hidden="true"
      style={{ backgroundColor: color }}
      className={cn(
        "inline-grid shrink-0 place-items-center font-bold tracking-tight text-white",
        size === "lg"
          ? "size-9 rounded-lg text-sm"
          : "size-6 rounded-md text-[0.65rem]",
        className,
      )}
    >
      {letters}
    </span>
  );
}
