import { describe, expect, it } from "vitest";
import css from "./index.css?raw";
import { TOOL_IDS, TOOL_TILES } from "./lib/tool-names";

type Rgb = [number, number, number]; // linear light, 0 to 1

function parseOklch(value: string): Rgb {
  const m = value.match(/^oklch\(([\d.]+) ([\d.]+) ([\d.]+)\)$/);
  if (!m) throw new Error(`not an opaque oklch color: ${value}`);
  const [L, C, h] = m.slice(1).map(Number) as Rgb;
  const a = C * Math.cos((h * Math.PI) / 180);
  const b = C * Math.sin((h * Math.PI) / 180);
  const l = (L + 0.3963377774 * a + 0.2158037573 * b) ** 3;
  const n = (L - 0.1055613458 * a - 0.0638541728 * b) ** 3;
  const s = (L - 0.0894841775 * a - 1.291485548 * b) ** 3;
  const rgb = [
    4.0767416621 * l - 3.3077115913 * n + 0.2309699292 * s,
    -1.2684380046 * l + 2.6097574011 * n - 0.3413193965 * s,
    -0.0041960863 * l - 0.7034186147 * n + 1.707614701 * s,
  ];
  return rgb.map((v) => Math.min(1, Math.max(0, v))) as Rgb;
}

const luminance = ([r, g, b]: Rgb) => 0.2126 * r + 0.7152 * g + 0.0722 * b;

// The WCAG contrast ratio of two colors.
function contrast(x: Rgb, y: Rgb): number {
  const [hi, lo] = [luminance(x), luminance(y)].sort((a, b) => b - a);
  return ((hi as number) + 0.05) / ((lo as number) + 0.05);
}

// The custom properties of one rule of index.css, such as ":root".
function tokens(selector: string): Record<string, string> {
  const start = css.indexOf(`\n${selector} {`);
  const body = css.slice(start, css.indexOf("\n}", start));
  return Object.fromEntries(
    [...body.matchAll(/--([\w-]+): ([^;]+);/g)].map((m) => [m[1], m[2]]),
  );
}

// Text color, then every background it is used on.
const PAIRS: [string, string[]][] = [
  ["foreground", ["background", "muted"]],
  ["card-foreground", ["card"]],
  ["muted-foreground", ["background", "card", "muted", "sidebar"]],
  ["primary-foreground", ["primary"]],
  ["link", ["background", "card", "sidebar", "primary-soft"]],
  ["success", ["background", "card", "success-soft"]],
  ["warning", ["background", "card", "warning-soft"]],
  ["destructive", ["background", "card", "destructive-soft"]],
  ["secondary-foreground", ["secondary"]],
  ["accent-foreground", ["accent"]],
  ["sidebar-foreground", ["sidebar"]],
  ["sidebar-accent-foreground", ["sidebar-accent"]],
];

describe.each([":root", ".dark"])("colors of %s", (selector) => {
  const theme = { ...tokens(":root"), ...tokens(selector) };
  const color = (name: string) => parseOklch(theme[name] ?? `missing ${name}`);

  it.each(
    PAIRS.flatMap(([text, backgrounds]) => backgrounds.map((b) => [text, b])),
  )("%s is readable on %s", (text, background) => {
    expect(
      contrast(color(text as string), color(background as string)),
    ).toBeGreaterThanOrEqual(4.5);
  });
});

it.each(TOOL_IDS)("the tile letters of %s are readable", (id) => {
  const white: Rgb = [1, 1, 1];
  expect(
    contrast(white, parseOklch(TOOL_TILES[id].color)),
  ).toBeGreaterThanOrEqual(4.5);
});

// Scrollbars and other native controls follow this, not the .dark class.
it("tells the browser which theme is on", () => {
  expect(css).toMatch(/:root \{[^}]*color-scheme: light;/);
  expect(css).toMatch(/\.dark \{[^}]*color-scheme: dark;/);
});
