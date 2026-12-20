import createClient from "openapi-fetch";
import type { components, paths } from "./schema";

export type Problem = components["schemas"]["Problem"];

export const api = createClient<paths>({
  baseUrl: "/api/v1",
  credentials: "same-origin",
});

export const UNAUTHORIZED_EVENT = "artio:unauthorized";

export class ApiError extends Error {
  status: number;
  problem?: Problem;
  constructor(status: number, problem?: Problem) {
    super(problem?.detail || problem?.title || `HTTP ${status}`);
    this.name = "ApiError";
    this.status = status;
    this.problem = problem;
  }
}

// The request got no answer at all: artio stopped, or was restarted on another
// port. fetch reports that in different words in every browser.
export class UnreachableError extends Error {
  constructor() {
    super("Can't reach artio. Is artio serve still running?");
    this.name = "UnreachableError";
  }
}

api.use({ onError: () => new UnreachableError() });

function isProblem(v: unknown): v is Problem {
  return typeof v === "object" && v !== null && "title" in v && "status" in v;
}

export function unwrap<T>(r: {
  data?: T;
  error?: unknown;
  response: Response;
}): T {
  if (r.response.ok && r.error === undefined) {
    return r.data as T;
  }
  const status = r.response.status;
  if (status === 401) {
    window.dispatchEvent(new Event(UNAUTHORIZED_EVENT));
  }
  throw new ApiError(status, isProblem(r.error) ? r.error : undefined);
}
