import { render, screen } from "@testing-library/react";
import { HttpResponse, http } from "msw";
import { expect, it } from "vitest";
import { App } from "@/app";
import { server } from "./server";

it("renders the app shell", async () => {
  server.use(http.get("/api/v1/tools", () => HttpResponse.json([])));
  render(<App initialPath="/" />);
  expect(await screen.findByRole("heading", { name: "artio" })).toBeTruthy();
});
