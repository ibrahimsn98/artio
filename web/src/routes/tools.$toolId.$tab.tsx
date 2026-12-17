import { createFileRoute } from "@tanstack/react-router";
import { tableSearchSchema } from "@/components/data-table";

export const Route = createFileRoute("/tools/$toolId/$tab")({
  validateSearch: tableSearchSchema,
  component: ToolPage,
});

function ToolPage() {
  const { toolId, tab } = Route.useParams();
  return (
    <h2 className="text-lg font-semibold">
      {toolId} / {tab}
    </h2>
  );
}
