import type { components } from "@/api/schema";
import { kindLabel, type Tab } from "@/lib/capabilities";

type Tool = components["schemas"]["Tool"];

export function UnsupportedState({ tool, kind }: { tool: Tool; kind: Tab }) {
  return (
    <p className="rounded-md border border-dashed p-6 text-sm text-muted-foreground">
      {`${tool.name} doesn't support ${kindLabel(kind)}.`}
    </p>
  );
}

export function UndetectedState({ tool }: { tool: Tool }) {
  return (
    <p
      className="rounded-md border border-dashed p-6 text-sm text-muted-foreground"
      title={tool.configDir}
    >
      {`${tool.name} not found at ${tool.displayDir}.`}
    </p>
  );
}
