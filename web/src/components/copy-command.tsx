import { CopyIcon } from "lucide-react";
import { useState } from "react";
import { Button } from "@/components/ui/button";

type Outcome = "Copied" | "Couldn't copy";

// A command to run in a terminal, with a button that copies it. The text
// stays selectable for when the browser refuses the clipboard.
export function CopyCommand({ command }: { command: string }) {
  const [outcome, setOutcome] = useState<Outcome | null>(null);
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(command);
      setOutcome("Copied");
    } catch {
      setOutcome("Couldn't copy");
    }
  };
  return (
    <div className="flex items-center gap-2">
      <code className="rounded-md bg-muted px-2.5 py-1.5 font-mono text-xs text-foreground">
        {command}
      </code>
      <Button
        variant="ghost"
        size="icon-sm"
        aria-label="Copy command"
        onClick={() => void copy()}
      >
        <CopyIcon />
      </Button>
      <span role="status" className="text-xs">
        {outcome}
      </span>
    </div>
  );
}
