import {
  QueryClient,
  QueryClientProvider,
  useQuery,
} from "@tanstack/react-query";
import { render, screen } from "@testing-library/react";
import { HttpResponse, http } from "msw";
import { describe, expect, it } from "vitest";
import { SessionGate } from "@/components/session-gate";
import { server } from "@/test/server";
import { ApiError, api, unwrap } from "./client";
import { toolsQuery } from "./queries";

const problem = (status: number, detail: string) =>
  HttpResponse.json(
    { type: "about:blank", title: "Error", status, detail },
    { status, headers: { "Content-Type": "application/problem+json" } },
  );

function Probe() {
  const q = useQuery(toolsQuery());
  return <p>{q.isSuccess ? "loaded" : "loading"}</p>;
}

describe("api client", () => {
  it("401 shows session expired", async () => {
    server.use(http.get("/api/v1/tools", () => problem(401, "no session")));
    const qc = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    });
    render(
      <QueryClientProvider client={qc}>
        <SessionGate>
          <Probe />
        </SessionGate>
      </QueryClientProvider>,
    );
    expect(
      await screen.findByText(
        "Session expired. Re-open the link printed by artio serve.",
      ),
    ).toBeTruthy();
  });

  it("renders children and fixture data when authorised", async () => {
    const qc = new QueryClient();
    render(
      <QueryClientProvider client={qc}>
        <SessionGate>
          <Probe />
        </SessionGate>
      </QueryClientProvider>,
    );
    expect(await screen.findByText("loaded")).toBeTruthy();
  });

  it("unwrap throws ApiError with problem detail", async () => {
    server.use(
      http.get("/api/v1/tools", () => problem(502, "claude: exit status 1")),
    );
    const r = await api.GET("/tools");
    let err: unknown;
    try {
      unwrap(r);
    } catch (e) {
      err = e;
    }
    expect(err).toBeInstanceOf(ApiError);
    expect((err as ApiError).status).toBe(502);
    expect((err as ApiError).problem?.detail).toBe("claude: exit status 1");
  });
});
