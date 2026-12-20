import { Link } from "@tanstack/react-router";
import { BlocksIcon, FolderSearchIcon } from "lucide-react";
import type { components } from "@/api/schema";
import { EmptyState } from "@/components/empty-state";
import { Button } from "@/components/ui/button";
import { kindLabel, landingTab, type Tab } from "@/lib/capabilities";

type Tool = components["schemas"]["Tool"];

export function UnsupportedState({ tool, kind }: { tool: Tool; kind: Tab }) {
  const instead = landingTab(tool);
  return (
    <div className="rounded-xl border bg-card">
      <EmptyState
        icon={BlocksIcon}
        title={`${tool.name} doesn't support ${kindLabel(kind)}.`}
        action={
          <Button variant="outline" asChild>
            <Link
              to="/tools/$toolId/$tab"
              params={{ toolId: tool.id, tab: instead }}
            >
              {`Go to ${kindLabel(instead)}`}
            </Link>
          </Button>
        }
      />
    </div>
  );
}

export function UndetectedState({ tool }: { tool: Tool }) {
  return (
    <div className="rounded-xl border bg-card">
      <EmptyState
        icon={FolderSearchIcon}
        title={
          <span title={tool.configDir}>
            {`${tool.name} not found at ${tool.displayDir}.`}
          </span>
        }
        action={
          <Button variant="outline" asChild>
            <Link to="/settings" search={{ tool: tool.id }}>
              Change its folder
            </Link>
          </Button>
        }
      >
        {`If you use ${tool.name}, its settings may be in another folder.`}
      </EmptyState>
    </div>
  );
}
