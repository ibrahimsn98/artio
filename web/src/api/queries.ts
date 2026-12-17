import { queryOptions } from "@tanstack/react-query";
import type { QueryKind } from "@/lib/capabilities";
import { api, unwrap } from "./client";
import type { components } from "./schema";

type ToolId = components["schemas"]["ToolId"];

export const toolsQuery = () =>
  queryOptions({
    queryKey: ["tools"] as const,
    queryFn: async () => unwrap(await api.GET("/tools")),
  });

type Schemas = components["schemas"];

// What each list endpoint returns, by query kind.
export type KindData = {
  marketplaces: Schemas["Marketplace"][];
  plugins: Schemas["Plugin"][];
  catalog: Schemas["CatalogEntry"][];
  skills: Schemas["Skill"][];
  mcp: Schemas["McpServer"][];
};

async function fetchKind(toolId: string, kind: QueryKind): Promise<unknown> {
  const params = { path: { tool: toolId as ToolId } };
  switch (kind) {
    case "marketplaces":
      return unwrap(await api.GET("/tools/{tool}/marketplaces", { params }));
    case "plugins":
      return unwrap(await api.GET("/tools/{tool}/plugins", { params }));
    case "catalog":
      return unwrap(await api.GET("/tools/{tool}/plugins/catalog", { params }));
    case "skills":
      return unwrap(await api.GET("/tools/{tool}/skills", { params }));
    case "mcp":
      return unwrap(await api.GET("/tools/{tool}/mcp-servers", { params }));
  }
}

export const resourceQuery = <K extends QueryKind>(toolId: string, kind: K) =>
  queryOptions({
    queryKey: ["tool", toolId, kind] as const,
    // The one cast: each branch of fetchKind returns exactly KindData[kind].
    queryFn: async () => (await fetchKind(toolId, kind)) as KindData[K],
  });

export const skillQuery = (toolId: string, name: string) =>
  queryOptions({
    queryKey: ["skill", toolId, name] as const,
    queryFn: async () =>
      unwrap(
        await api.GET("/tools/{tool}/skills/{name}", {
          params: { path: { tool: toolId as ToolId, name } },
        }),
      ),
  });

export const updatesQuery = () =>
  queryOptions({
    queryKey: ["updates"] as const,
    queryFn: async () => unwrap(await api.GET("/updates")),
  });

export const settingsQuery = () =>
  queryOptions({
    queryKey: ["settings"] as const,
    queryFn: async () => unwrap(await api.GET("/settings")),
  });
