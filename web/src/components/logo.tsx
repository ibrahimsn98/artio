import { cn } from "@/lib/utils";

// The mark from public/favicon.svg, in the theme's colors. Decorative: put
// the name next to it.
export function Logo({ className }: { className?: string }) {
  return (
    <svg
      viewBox="0 0 32 32"
      aria-hidden="true"
      className={cn("size-6 shrink-0", className)}
    >
      <rect width="32" height="32" rx="7" className="fill-primary" />
      <g
        fill="none"
        strokeWidth="3"
        strokeLinecap="round"
        className="stroke-primary-foreground"
      >
        <circle cx="16" cy="16" r="5.5" />
        <path d="M21.5 10.5v11" />
      </g>
    </svg>
  );
}
