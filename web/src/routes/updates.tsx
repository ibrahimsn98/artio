import { createFileRoute } from "@tanstack/react-router";

export const Route = createFileRoute("/updates")({
  component: () => <h2 className="text-lg font-semibold">Updates</h2>,
});
