import { createFileRoute } from "@tanstack/react-router";

export const Route = createFileRoute("/")({
  component: () => <h2 className="text-lg font-semibold">Overview</h2>,
});
