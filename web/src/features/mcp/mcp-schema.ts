import { z } from "zod";
import type { components } from "@/api/schema";

export type McpServer = components["schemas"]["McpServer"];

// What the API sends in place of every secret value. A PUT that sends it back
// unchanged keeps the stored value, so it must never be altered here.
export const MASK = "••••••";

const NAME = /^[^\s]+$/;

// A row of the active group. A value holding the mask plus other text would be
// stored as a new secret (the server only recognises the exact mask), so it is
// rejected: the user must replace the whole masked value.
const kvRow = z.object({
  key: z.string().min(1, "Key is required"),
  value: z
    .string()
    .refine(
      (v) => v === MASK || !v.includes(MASK),
      "Replace the whole masked value.",
    ),
});
// Rows of the inactive group are never validated or sent.
const looseRow = z.object({ key: z.string(), value: z.string() });
export type KvRow = z.infer<typeof kvRow>;

const kvList = z.array(kvRow).superRefine((rows, ctx) => {
  const seen = new Set<string>();
  rows.forEach((row, i) => {
    if (seen.has(row.key)) {
      ctx.addIssue({
        code: "custom",
        path: [i, "key"],
        message: "Duplicate key",
      });
    }
    seen.add(row.key);
  });
});

// Every member carries every field, so the form can switch transport without
// losing what was typed in the other group. Only the active group is
// validated, and toMcpServer sends only the active group.
const shared = {
  name: z.string().regex(NAME, "Name is required and must not contain spaces"),
  command: z.string(),
  args: z.array(z.string()),
  env: z.array(looseRow),
  url: z.string(),
  headers: z.array(looseRow),
};

export const TRANSPORTS = ["stdio", "http", "sse", "ws"] as const;

export const mcpFormSchema = z.discriminatedUnion("transport", [
  z.object({
    ...shared,
    transport: z.literal("stdio"),
    command: z.string().min(1, "Command is required"),
    env: kvList,
  }),
  z.object({
    ...shared,
    transport: z.enum(["http", "sse", "ws"]),
    // Not z.url(): tools expand ${VAR:-default} in a url, so a valid one
    // need not parse. Like the server, require only that there is one.
    url: z.string().trim().min(1, "URL is required"),
    headers: kvList,
  }),
]);

export type McpFormInput = z.input<typeof mcpFormSchema>;
export type McpFormValues = z.output<typeof mcpFormSchema>;

const toRecord = (rows: KvRow[]): Record<string, string> =>
  Object.fromEntries(rows.map((r) => [r.key, r.value]));

const toRows = (rec: Record<string, string> | undefined): KvRow[] =>
  Object.entries(rec ?? {}).map(([key, value]) => ({ key, value }));

// The API replaces a server member by member, so an empty group is omitted
// (deleted), not sent as {} or [].
//
// On edit, `base` is the server as listed: extra, scope and enabled are not
// editable here and are copied back untouched, masked leaves included, so the
// server restores them instead of deleting tool-specific keys.
export function toMcpServer(v: McpFormValues, base?: McpServer): McpServer {
  const out: McpServer = { name: v.name, transport: v.transport };
  if (v.transport === "stdio") {
    out.command = v.command;
    const args = v.args.filter((a) => a !== "");
    if (args.length > 0) out.args = args;
    if (v.env.length > 0) out.env = toRecord(v.env);
  } else {
    out.url = v.url;
    if (v.headers.length > 0) out.headers = toRecord(v.headers);
  }
  if (base) {
    if (base.enabled !== undefined) out.enabled = base.enabled;
    if (base.extra !== undefined) out.extra = base.extra;
    if (base.scope !== undefined) out.scope = base.scope;
  }
  return out;
}

export function fromMcpServer(s: McpServer): McpFormInput {
  return {
    name: s.name,
    transport: s.transport,
    command: s.command ?? "",
    args: s.args ?? [],
    env: toRows(s.env),
    url: s.url ?? "",
    headers: toRows(s.headers),
  };
}
