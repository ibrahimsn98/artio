const MINUTE = 60;
const HOUR = 60 * MINUTE;
const DAY = 24 * HOUR;
const MONTH = 30 * DAY;
const YEAR = 365 * DAY;

// In English like the rest of the UI, not in the browser's language.
const format = new Intl.RelativeTimeFormat("en", { numeric: "auto" });

// How long ago `at` was, in whole units: "5 minutes ago", "yesterday".
export function relativeTime(at: string, now: number): string {
  const seconds = Math.floor((now - Date.parse(at)) / 1000);
  if (seconds < MINUTE) return "just now";
  const ago = (unit: Intl.RelativeTimeFormatUnit, size: number) =>
    format.format(-Math.floor(seconds / size), unit);
  if (seconds < HOUR) return ago("minute", MINUTE);
  if (seconds < DAY) return ago("hour", HOUR);
  if (seconds < MONTH) return ago("day", DAY);
  if (seconds < YEAR) return ago("month", MONTH);
  return ago("year", YEAR);
}
