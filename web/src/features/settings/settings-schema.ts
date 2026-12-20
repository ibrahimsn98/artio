import { z } from "zod";
import type { components } from "@/api/schema";
import { TOOL_IDS } from "@/lib/tool-names";

type Settings = components["schemas"]["Settings"];
type Override = components["schemas"]["ToolOverride"];

// Go time.ParseDuration for positive values: one or more number+unit parts
// ("6h", "1h30m", "1.5s"); every part needs a unit. The server rejects zero,
// so the form does too.
const DURATION = /^((\d+(\.\d*)?|\.\d+)(ns|us|µs|μs|ms|s|m|h))+$/;
export const durationSchema = z
  .string()
  .regex(DURATION, "Use a duration like 6h or 1h30m.")
  .refine((v) => /[1-9]/.test(v), "Must be greater than zero.");

const PORT_MESSAGE = "Enter a port from 1 to 65535.";
const portSchema = z
  .string()
  .regex(/^\d+$/, PORT_MESSAGE)
  .refine((v) => Number(v) >= 1 && Number(v) <= 65535, PORT_MESSAGE);

// The server takes both paths as they are: it knows no "~", and a relative
// one would depend on where artio serve was started.
export const folderSchema = z
  .string()
  .refine(
    (v) => v === "" || v.startsWith("/"),
    "Enter the full path of the folder, starting with /",
  );
// A name without a path is looked up on PATH.
export const programSchema = z
  .string()
  .refine(
    (v) => v.startsWith("/") || !v.includes("/"),
    "Enter a full path that starts with /, or just the program's name.",
  );

export const settingsFormSchema = z.object({
  port: portSchema,
  updateStaleAfter: durationSchema,
  commandTimeout: durationSchema,
  tools: z.record(
    z.string(),
    z.object({
      configDir: folderSchema,
      binary: programSchema,
      disabled: z.boolean(),
    }),
  ),
});

export type FormValues = z.infer<typeof settingsFormSchema>;

const emptyOverride: Override = { configDir: "", binary: "", disabled: false };

// Every tool is in the form, not only those GET /tools lists: it leaves out
// disabled tools, and PUT /settings replaces the whole file, so a tool missing
// from the form would lose its override and be re-enabled.
export function toForm(s: Settings): FormValues {
  return {
    port: String(s.port),
    updateStaleAfter: s.updateStaleAfter,
    commandTimeout: s.commandTimeout,
    tools: Object.fromEntries(
      TOOL_IDS.map((id) => [id, { ...emptyOverride, ...s.tools[id] }]),
    ),
  };
}

// Starts from what the server holds, so nothing the form does not show is
// dropped.
export function toSettings(v: FormValues, base: Settings): Settings {
  return {
    port: Number(v.port),
    updateStaleAfter: v.updateStaleAfter,
    commandTimeout: v.commandTimeout,
    tools: { ...base.tools, ...v.tools },
  };
}
