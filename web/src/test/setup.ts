import { cleanup } from "@testing-library/react";
import { afterAll, afterEach } from "vitest";
import { server } from "./server";

// Listen at load, not in beforeAll: openapi-fetch captures globalThis.fetch
// when the client module is created, so MSW must patch it first.
server.listen({ onUnhandledFrame: "error" });
afterEach(() => {
  cleanup();
  server.resetHandlers();
});
afterAll(() => server.close());

// jsdom does not implement scrolling; the router and long lists use it.
window.scrollTo = () => {};
Element.prototype.scrollIntoView = () => {};

// Node's Request rejects relative URLs; the browser resolves them against the
// page origin. Do the same so the production client (baseUrl "/api/v1") works.
const NativeRequest = globalThis.Request;
globalThis.Request = class extends NativeRequest {
  constructor(input: RequestInfo | URL, init?: RequestInit) {
    super(
      typeof input === "string" && input.startsWith("/")
        ? new URL(input, window.location.origin).href
        : input,
      init,
    );
  }
};
