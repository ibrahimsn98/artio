const MAX_LINES = 3;
const MAX_CHARS = 300;
const ESC = 0x1b;
const BEL = 0x07;

// Like the CLI's stripControl: control characters other than newline and
// tab, bidi controls and line separators are dropped. Escape sequences go
// whole: CSI (ESC [ ... final byte) and OSC (ESC ] ... BEL or ESC \), so
// their parameters do not show as text.
function stripTerminal(s: string): string {
  let out = "";
  for (let i = 0; i < s.length; i++) {
    const c = s.charCodeAt(i);
    if (c === ESC) {
      const next = s[i + 1];
      if (next === "[") {
        i += 2;
        while (i < s.length) {
          const b = s.charCodeAt(i);
          if (b >= 0x40 && b <= 0x7e) break;
          i++;
        }
      } else if (next === "]") {
        i += 2;
        while (i < s.length) {
          const b = s.charCodeAt(i);
          if (b === BEL) break;
          if (b === ESC && s[i + 1] === "\\") {
            i++;
            break;
          }
          i++;
        }
      } else {
        i++;
      }
      continue;
    }
    const control =
      (c < 0x20 && c !== 0x0a && c !== 0x09 && c !== 0x0d) ||
      (c >= 0x7f && c <= 0x9f) ||
      (c >= 0x202a && c <= 0x202e) ||
      (c >= 0x2066 && c <= 0x2069) ||
      c === 0x2028 ||
      c === 0x2029;
    if (!control) out += s[i];
  }
  return out;
}

// The end of a command's output, for a toast: the last few non-empty lines
// as plain text, at most 300 characters (cut at the front). A carriage
// return rewrites its line, as a terminal shows progress. The server
// already redacts secrets from the output.
export function outputTail(output: string): string {
  const lines = stripTerminal(output)
    .split("\n")
    .map((l) => {
      const parts = l.replace(/\r$/, "").split("\r");
      return (parts[parts.length - 1] ?? "").trimEnd();
    })
    .filter((l) => l.trim() !== "");
  const tail = lines.slice(-MAX_LINES).join("\n");
  return tail.length > MAX_CHARS
    ? `…${tail.slice(tail.length - MAX_CHARS + 1)}`
    : tail;
}
