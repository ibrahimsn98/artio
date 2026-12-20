import { useQuery } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { expect, it, vi } from "vitest";
import { toolsQuery } from "@/api/queries";
import { renderWithClient } from "@/test/render";
import { server } from "@/test/server";
import { ErrorState } from "./error-state";

it("shows what went wrong", () => {
  render(<ErrorState error={new Error("claude: exit status 1")} />);
  const alert = screen.getByRole("alert");
  expect(alert.textContent).toContain("Something went wrong");
  expect(alert.textContent).toContain("claude: exit status 1");
  expect(screen.queryByRole("button")).toBeNull();
});

it("offers to try again", async () => {
  const onRetry = vi.fn();
  render(<ErrorState error={new Error("boom")} onRetry={onRetry} />);
  await userEvent.click(screen.getByRole("button", { name: "Try again" }));
  expect(onRetry).toHaveBeenCalledOnce();
});

function Probe() {
  const q = useQuery({ ...toolsQuery(), retry: false });
  if (q.isError)
    return <ErrorState error={q.error} onRetry={() => void q.refetch()} />;
  return <p>{q.isSuccess ? "loaded" : "loading"}</p>;
}

it("says so when artio itself does not answer, and recovers", async () => {
  server.use(http.get("/api/v1/tools", () => HttpResponse.error()));
  renderWithClient(<Probe />);
  const alert = await screen.findByRole("alert");
  expect(alert.textContent).toContain("Can't reach artio");
  expect(alert.textContent).toContain("artio serve");
  server.use(http.get("/api/v1/tools", () => HttpResponse.json([])));
  await userEvent.click(screen.getByRole("button", { name: "Try again" }));
  expect(await screen.findByText("loaded")).toBeTruthy();
});
