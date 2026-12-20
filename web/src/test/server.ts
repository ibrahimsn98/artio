import { HttpResponse, http } from "msw";
import { setupServer } from "msw/node";
import { tools } from "./fixtures";

// Fixture-backed defaults; tests override with server.use().
export const handlers = [
  http.get("/api/v1/tools", () => HttpResponse.json(tools)),
  http.get("/api/v1/tools/:tool/marketplaces", () => HttpResponse.json([])),
  http.get("/api/v1/tools/:tool/plugins", () => HttpResponse.json([])),
  http.get("/api/v1/tools/:tool/plugins/catalog", () => HttpResponse.json([])),
  http.get("/api/v1/tools/:tool/skills", () => HttpResponse.json([])),
  http.get("/api/v1/tools/:tool/mcp-servers", () => HttpResponse.json([])),
  http.get("/api/v1/updates", () =>
    HttpResponse.json({ stale: false, items: [] }),
  ),
  http.get("/api/v1/settings", () =>
    HttpResponse.json({
      port: 7777,
      updateStaleAfter: "6h",
      commandTimeout: "2m",
      tools: {},
    }),
  ),
];

export const server = setupServer(...handlers);
