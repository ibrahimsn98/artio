import { createFileRoute } from "@tanstack/react-router";
import { z } from "zod";
import { tableSearchSchema } from "@/components/data-table";
import { UpdatesTable } from "@/features/updates/updates-table";

const updatesSearchSchema = tableSearchSchema.extend({
  all: z.boolean().optional().catch(undefined),
});

export const Route = createFileRoute("/updates")({
  validateSearch: updatesSearchSchema,
  component: UpdatesPage,
});

function UpdatesPage() {
  const search = Route.useSearch();
  const navigate = Route.useNavigate();
  return (
    <UpdatesTable
      search={search}
      // Replace, not push: typing in the filter must not pile up history.
      onSearchChange={(next) => void navigate({ search: next, replace: true })}
    />
  );
}
