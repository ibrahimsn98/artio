import type { components } from "@/api/schema";
import { cn } from "@/lib/utils";

type Tool = components["schemas"]["Tool"];

// Where a tool keeps its files, and its version if known.
export function ToolFolder({
  tool,
  className,
}: {
  tool: Tool;
  className?: string;
}) {
  return (
    <p
      title={tool.configDir}
      className={cn("text-sm text-muted-foreground", className)}
    >
      {tool.displayDir}
      {tool.version ? ` · ${tool.version}` : ""}
    </p>
  );
}
