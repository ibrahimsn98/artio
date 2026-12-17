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

export const resourceQuery = (
  toolId: string,
  kind: QueryKind,
  opts: { reveal?: boolean } = {},
) => {
  const tool = toolId as ToolId;
  const path = { tool };
  return queryOptions({
    queryKey: opts.reveal
      ? (["tool", toolId, kind, "reveal"] as const)
      : (["tool", toolId, kind] as const),
    queryFn: async () => {
      switch (kind) {
        case "marketplaces":
          return unwrap(
            await api.GET("/tools/{tool}/marketplaces", { params: { path } }),
          );
        case "plugins":
          return unwrap(
            await api.GET("/tools/{tool}/plugins", { params: { path } }),
          );
        case "catalog":
          return unwrap(
            await api.GET("/tools/{tool}/plugins/catalog", {
              params: { path },
            }),
          );
        case "skills":
          return unwrap(
            await api.GET("/tools/{tool}/skills", { params: { path } }),
          );
        case "mcp":
          return unwrap(
            await api.GET("/tools/{tool}/mcp-servers", {
              params: {
                path,
                query: opts.reveal ? { reveal: true } : undefined,
              },
            }),
          );
      }
    },
  });
};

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
