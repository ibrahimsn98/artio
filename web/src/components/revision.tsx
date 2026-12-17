import { shortRevision } from "@/lib/revision";

// A revision for display: long hashes are shortened, the full value stays
// available on hover.
export function Revision({ value }: { value: string }) {
  return (
    <span className="font-mono" title={value}>
      {shortRevision(value)}
    </span>
  );
}
