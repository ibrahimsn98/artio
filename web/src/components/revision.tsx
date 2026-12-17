import { shortRevision } from "@/lib/revision";
import { cn } from "@/lib/utils";

// A revision for display: long hashes are shortened and set in monospace,
// the full value stays available on hover. Anything else renders as is.
export function Revision({ value }: { value: string }) {
  const short = shortRevision(value);
  return (
    <span className={cn(short !== value && "font-mono")} title={value}>
      {short}
    </span>
  );
}
