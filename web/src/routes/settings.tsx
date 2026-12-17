import { createFileRoute } from "@tanstack/react-router";

export const Route = createFileRoute("/settings")({
  component: () => <h2 className="text-lg font-semibold">Settings</h2>,
});
