const HASH = /^[0-9a-f]{13,}$/i;
const SHORT = 12;

// A git SHA or content hash is unreadable at full length; anything else
// (semver, "unknown", a version that merely contains hex) is left alone.
export function shortRevision(value: string): string {
  return HASH.test(value) ? value.slice(0, SHORT) : value;
}
