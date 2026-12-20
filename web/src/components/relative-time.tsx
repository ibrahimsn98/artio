import { useEffect, useState } from "react";
import { relativeTime } from "@/lib/relative-time";

const REFRESH_MS = 30_000;

// A time as "5 minutes ago", with the exact one on hover. It keeps counting
// while the page stays open.
export function RelativeTime({ value }: { value: string }) {
  const [now, setNow] = useState(Date.now);
  useEffect(() => {
    const id = setInterval(() => setNow(Date.now()), REFRESH_MS);
    return () => clearInterval(id);
  }, []);
  return (
    <time dateTime={value} title={new Date(value).toLocaleString()}>
      {relativeTime(value, now)}
    </time>
  );
}
