import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { expect, it } from "vitest";
import { renderTab } from "@/test/render";
import { server } from "@/test/server";
import { fromMcpServer, mcpFormSchema, toMcpServer } from "./mcp-schema";
import { McpTable } from "./mcp-table";

const MASK = "••••••";
const ok = { commands: [], output: "", file: "", restartHint: false };

const api = {
  name: "api",
  transport: "stdio",
  command: "npx",
  args: ["-y", "@acme/mcp"],
  env: { K: MASK, OTHER: MASK },
  extra: { timeout: 30000, oauth: { clientSecret: MASK } },
  scope: "user",
};

const remote = {
  name: "web",
  transport: "http",
  url: "https://mcp.example.com",
  headers: { Authorization: MASK },
  enabled: true,
};

function useList(items: unknown[]) {
  server.use(
    http.get("/api/v1/tools/:tool/mcp-servers", () => HttpResponse.json(items)),
  );
}

function capturePut(tool: string, name: string) {
  const bodies: Record<string, unknown>[] = [];
  server.use(
    http.put(
      `/api/v1/tools/${tool}/mcp-servers/${name}`,
      async ({ request }) => {
        bodies.push((await request.json()) as Record<string, unknown>);
        return HttpResponse.json(ok);
      },
    ),
  );
  return bodies;
}

async function openActions(
  user: ReturnType<typeof userEvent.setup>,
  name: string,
) {
  const row = (await screen.findByText(name)).closest("tr") as HTMLElement;
  await user.click(
    within(row).getByRole("button", { name: `Actions for ${name}` }),
  );
}

async function openEdit(user: ReturnType<typeof userEvent.setup>) {
  await openActions(user, "api");
  await user.click(await screen.findByRole("menuitem", { name: "Edit" }));
  return screen.findByRole("dialog");
}

it("keeps masked secrets on submit", async () => {
  useList([api]);
  const bodies = capturePut("claude-code", "api");
  const user = userEvent.setup();
  renderTab(McpTable, "claude-code");
  const dialog = await openEdit(user);
  const command = within(dialog).getByLabelText("Command");
  await user.clear(command);
  await user.type(command, "node");
  await user.click(within(dialog).getByRole("button", { name: "Continue" }));
  expect(
    await screen.findByText(
      "claude mcp remove --scope user -- api && claude mcp add-json --scope user -- api -",
    ),
  ).toBeTruthy();
  await user.click(screen.getByRole("button", { name: "Save" }));
  await waitFor(() => expect(bodies).toHaveLength(1));
  const body = bodies[0] as { env: Record<string, string>; command: string };
  expect(body.command).toBe("node");
  expect(body.env.K).toBe(MASK);
  expect(body.env.OTHER).toBe(MASK);
});

it("edit preserves extra", async () => {
  useList([api]);
  const bodies = capturePut("claude-code", "api");
  const user = userEvent.setup();
  renderTab(McpTable, "claude-code");
  const dialog = await openEdit(user);
  await user.click(within(dialog).getByRole("button", { name: "Continue" }));
  await user.click(await screen.findByRole("button", { name: "Save" }));
  await waitFor(() => expect(bodies).toHaveLength(1));
  expect(bodies[0]?.extra).toEqual({
    timeout: 30000,
    oauth: { clientSecret: MASK },
  });
  expect(bodies[0]?.scope).toBe("user");
});

it("a cleared value sends empty and a deleted row is omitted", async () => {
  useList([api]);
  const bodies = capturePut("claude-code", "api");
  const user = userEvent.setup();
  renderTab(McpTable, "claude-code");
  const dialog = await openEdit(user);
  await user.clear(within(dialog).getByLabelText("env value 1"));
  await user.click(
    within(dialog).getByRole("button", { name: "Remove env 2" }),
  );
  await user.click(within(dialog).getByRole("button", { name: "Continue" }));
  await user.click(await screen.findByRole("button", { name: "Save" }));
  await waitFor(() => expect(bodies).toHaveLength(1));
  expect(bodies[0]?.env).toEqual({ K: "" });
});

it("the name is read-only on edit", async () => {
  useList([api]);
  const user = userEvent.setup();
  renderTab(McpTable, "claude-code");
  const dialog = await openEdit(user);
  const name = within(dialog).getByLabelText("Name") as HTMLInputElement;
  expect(name.value).toBe("api");
  expect(name.readOnly).toBe(true);
});

it("the eye toggle shows only the typed value", async () => {
  useList([api]);
  const user = userEvent.setup();
  renderTab(McpTable, "claude-code");
  const dialog = await openEdit(user);
  const value = within(dialog).getByLabelText(
    "env value 1",
  ) as HTMLInputElement;
  expect(value.type).toBe("password");
  await user.click(
    within(dialog).getByRole("button", { name: "Show env value 1" }),
  );
  expect(value.type).toBe("text");
  expect(value.value).toBe(MASK);
});

it("switching transport shows url and headers", async () => {
  useList([]);
  const user = userEvent.setup();
  renderTab(McpTable, "claude-code");
  await user.click(
    await screen.findByRole("button", { name: "Add MCP server" }),
  );
  const dialog = await screen.findByRole("dialog");
  expect(within(dialog).getByLabelText("Command")).toBeTruthy();
  expect(within(dialog).queryByLabelText("URL")).toBeNull();
  await user.click(within(dialog).getByRole("combobox", { name: "Transport" }));
  await user.click(await screen.findByRole("option", { name: "http" }));
  expect(within(dialog).getByLabelText("URL")).toBeTruthy();
  expect(
    within(dialog).getByRole("button", { name: "Add header" }),
  ).toBeTruthy();
  expect(within(dialog).queryByLabelText("Command")).toBeNull();
});

it("validates command required for stdio", async () => {
  useList([]);
  const user = userEvent.setup();
  renderTab(McpTable, "claude-code");
  await user.click(
    await screen.findByRole("button", { name: "Add MCP server" }),
  );
  const dialog = await screen.findByRole("dialog");
  await user.type(within(dialog).getByLabelText("Name"), "svc");
  await user.click(within(dialog).getByRole("button", { name: "Continue" }));
  expect(await within(dialog).findByText("Command is required")).toBeTruthy();
});

it("rejects duplicate keys and an empty url", async () => {
  useList([]);
  const user = userEvent.setup();
  renderTab(McpTable, "claude-code");
  await user.click(
    await screen.findByRole("button", { name: "Add MCP server" }),
  );
  const dialog = await screen.findByRole("dialog");
  await user.type(within(dialog).getByLabelText("Name"), "svc");
  await user.type(within(dialog).getByLabelText("Command"), "node");
  for (const n of [1, 2]) {
    await user.click(
      within(dialog).getByRole("button", { name: "Add env variable" }),
    );
    await user.type(within(dialog).getByLabelText(`env key ${n}`), "A");
  }
  await user.click(within(dialog).getByRole("button", { name: "Continue" }));
  expect(await within(dialog).findByText("Duplicate key")).toBeTruthy();

  const withUrl = (url: string) =>
    mcpFormSchema.safeParse({
      name: "x",
      transport: "http",
      command: "",
      args: [],
      env: [],
      url,
      headers: [],
    }).success;
  expect(withUrl("")).toBe(false);
  expect(withUrl("   ")).toBe(false);
});

it("a templated url, as tools allow, is accepted and saved", async () => {
  // Tools expand ${VAR} and ${VAR:-default} in a url, so it need not parse
  // as a URL; the server only requires one.
  // biome-ignore lint/suspicious/noTemplateCurlyInString: the tool's syntax, not JS
  const templated = "${API_BASE:-https://x}/mcp";
  useList([{ ...remote, url: templated }]);
  const bodies = capturePut("claude-code", "web");
  const user = userEvent.setup();
  renderTab(McpTable, "claude-code");
  await openActions(user, "web");
  await user.click(await screen.findByRole("menuitem", { name: "Edit" }));
  const dialog = await screen.findByRole("dialog");
  await user.click(within(dialog).getByRole("button", { name: "Continue" }));
  await user.click(await screen.findByRole("button", { name: "Save" }));
  await waitFor(() => expect(bodies).toHaveLength(1));
  expect(bodies[0]?.url).toBe(templated);
});

it("add posts a new server through the confirm dialog", async () => {
  useList([]);
  const bodies: unknown[] = [];
  server.use(
    http.post("/api/v1/tools/omp/mcp-servers", async ({ request }) => {
      bodies.push(await request.json());
      return HttpResponse.json(ok);
    }),
  );
  const user = userEvent.setup();
  renderTab(McpTable, "omp");
  await user.click(
    await screen.findByRole("button", { name: "Add MCP server" }),
  );
  const dialog = await screen.findByRole("dialog");
  await user.type(within(dialog).getByLabelText("Name"), "svc");
  await user.type(within(dialog).getByLabelText("Command"), "node");
  await user.click(
    within(dialog).getByRole("button", { name: "Add env variable" }),
  );
  await user.type(within(dialog).getByLabelText("env key 1"), "TOKEN");
  await user.type(within(dialog).getByLabelText("env value 1"), "sk-test-123");
  await user.click(within(dialog).getByRole("button", { name: "Continue" }));
  expect(await screen.findByText("$HOME/.omp/agent/mcp.json")).toBeTruthy();
  await user.click(screen.getByRole("button", { name: "Add" }));
  await waitFor(() => expect(bodies).toHaveLength(1));
  expect(bodies[0]).toEqual({
    name: "svc",
    transport: "stdio",
    command: "node",
    env: { TOKEN: "sk-test-123" },
  });
});

it("fromMcpServer/toMcpServer round trip", () => {
  const stdio = {
    name: "api",
    transport: "stdio" as const,
    command: "npx",
    args: ["-y", "pkg"],
    env: { K: MASK, PLAIN: "v" },
  };
  expect(toMcpServer(fromMcpServer(stdio))).toEqual(stdio);
  const http = {
    name: "web",
    transport: "sse" as const,
    url: "https://x.example.com/sse",
    headers: { Authorization: MASK },
  };
  expect(toMcpServer(fromMcpServer(http))).toEqual(http);
  const full = {
    ...stdio,
    enabled: false,
    scope: "user" as const,
    extra: { a: 1 },
  };
  expect(toMcpServer(fromMcpServer(full), full)).toEqual(full);
});

it("enable switch hidden when unsupported", async () => {
  useList([remote]);
  renderTab(McpTable, "claude-code");
  await screen.findByText("web");
  expect(screen.queryByRole("switch")).toBeNull();
});

it("enable switch confirms and is not optimistic", async () => {
  useList([remote]);
  let disabled = 0;
  server.use(
    http.post("/api/v1/tools/codex/mcp-servers/web/disable", () => {
      disabled++;
      return HttpResponse.json(ok);
    }),
  );
  const user = userEvent.setup();
  renderTab(McpTable, "codex");
  const sw = await screen.findByRole("switch", { name: "Disable web" });
  await user.click(sw);
  expect(await screen.findByText("$HOME/.codex/config.toml")).toBeTruthy();
  expect(sw.getAttribute("aria-checked")).toBe("true");
  await user.click(screen.getByRole("button", { name: "Disable" }));
  await waitFor(() => expect(disabled).toBe(1));
});

it("remove confirms with the exact command", async () => {
  useList([api]);
  let removed = 0;
  server.use(
    http.delete("/api/v1/tools/claude-code/mcp-servers/api", () => {
      removed++;
      return HttpResponse.json(ok);
    }),
  );
  const user = userEvent.setup();
  renderTab(McpTable, "claude-code");
  await openActions(user, "api");
  await user.click(await screen.findByRole("menuitem", { name: "Remove" }));
  expect(
    await screen.findByText("claude mcp remove --scope user -- api"),
  ).toBeTruthy();
  await user.click(screen.getByRole("button", { name: "Remove" }));
  await waitFor(() => expect(removed).toBe(1));
});

it("reveal requests that server only and clears the cache on close", async () => {
  useList([
    { ...api, env: { K: MASK } },
    { name: "other", transport: "stdio", command: "x" },
  ]);
  const urls: string[] = [];
  server.use(
    http.get("/api/v1/tools/claude-code/mcp-servers/:name", ({ request }) => {
      urls.push(new URL(request.url).pathname + new URL(request.url).search);
      return HttpResponse.json({ ...api, env: { K: "sk-test-123" } });
    }),
  );
  const user = userEvent.setup();
  const { queryClient } = renderTab(McpTable, "claude-code");
  await openActions(user, "api");
  await user.click(
    await screen.findByRole("menuitem", { name: "Reveal secrets" }),
  );
  expect(await screen.findByText("sk-test-123")).toBeTruthy();
  expect(urls).toEqual([
    "/api/v1/tools/claude-code/mcp-servers/api?reveal=true",
  ]);
  const key = ["tool", "claude-code", "mcp", "api", "reveal"];
  expect(
    queryClient.getQueryCache().find({ queryKey: key, exact: true }),
  ).toBeDefined();
  await user.keyboard("{Escape}");
  await waitFor(() => expect(screen.queryByText("sk-test-123")).toBeNull());
  expect(
    queryClient.getQueryCache().find({ queryKey: key, exact: true }),
  ).toBeUndefined();
  expect(urls).toHaveLength(1);
});

it("a blank row in the hidden group does not block submit", async () => {
  useList([]);
  const bodies: unknown[] = [];
  server.use(
    http.post("/api/v1/tools/claude-code/mcp-servers", async ({ request }) => {
      bodies.push(await request.json());
      return HttpResponse.json(ok);
    }),
  );
  const user = userEvent.setup();
  renderTab(McpTable, "claude-code");
  await user.click(
    await screen.findByRole("button", { name: "Add MCP server" }),
  );
  const dialog = await screen.findByRole("dialog");
  await user.type(within(dialog).getByLabelText("Name"), "svc");
  await user.click(
    within(dialog).getByRole("button", { name: "Add env variable" }),
  );
  await user.click(within(dialog).getByRole("combobox", { name: "Transport" }));
  await user.click(await screen.findByRole("option", { name: "http" }));
  await user.type(
    within(dialog).getByLabelText("URL"),
    "https://x.example.com",
  );
  await user.click(within(dialog).getByRole("button", { name: "Continue" }));
  await user.click(await screen.findByRole("button", { name: "Add" }));
  await waitFor(() => expect(bodies).toHaveLength(1));
  expect(bodies[0]).toEqual({
    name: "svc",
    transport: "http",
    url: "https://x.example.com",
  });
});

it("typing after a mask is rejected", async () => {
  useList([api]);
  const bodies = capturePut("claude-code", "api");
  const user = userEvent.setup();
  renderTab(McpTable, "claude-code");
  const dialog = await openEdit(user);
  const value = within(dialog).getByLabelText("env value 1");
  await user.click(value);
  await user.keyboard("{End}sk-new");
  expect((value as HTMLInputElement).value).toBe(`${MASK}sk-new`);
  await user.click(within(dialog).getByRole("button", { name: "Continue" }));
  expect(
    await within(dialog).findByText("Replace the whole masked value."),
  ).toBeTruthy();
  expect(bodies).toEqual([]);
});

it("focusing a masked value selects it so typing replaces it", async () => {
  useList([api]);
  const bodies = capturePut("claude-code", "api");
  const user = userEvent.setup();
  renderTab(McpTable, "claude-code");
  const dialog = await openEdit(user);
  await user.click(within(dialog).getByLabelText("env value 1"));
  await user.keyboard("sk-new");
  await user.click(within(dialog).getByRole("button", { name: "Continue" }));
  await user.click(await screen.findByRole("button", { name: "Save" }));
  await waitFor(() => expect(bodies).toHaveLength(1));
  expect(bodies[0]?.env).toEqual({ K: "sk-new", OTHER: MASK });
});

it.each(["Edit", "Reveal secrets"])(
  "gives the focus back after %s",
  async (action) => {
    useList([api]);
    server.use(
      http.get("/api/v1/tools/claude-code/mcp-servers/api", () =>
        HttpResponse.json(api),
      ),
    );
    const user = userEvent.setup();
    renderTab(McpTable, "claude-code");
    await openActions(user, "api");
    await user.click(await screen.findByRole("menuitem", { name: action }));
    const dialog = await screen.findByRole("dialog");
    await waitFor(() =>
      expect(dialog.contains(document.activeElement)).toBe(true),
    );
    await user.keyboard("{Escape}");
    await waitFor(() =>
      expect(document.activeElement).toBe(
        screen.getByRole("button", { name: "Actions for api" }),
      ),
    );
  },
);
