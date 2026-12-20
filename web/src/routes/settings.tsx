import { createFileRoute } from "@tanstack/react-router";
import { z } from "zod";
import { SettingsPage } from "@/features/settings/settings-form";
import { TOOL_IDS } from "@/lib/tool-names";

// tool opens that tool's section.
const settingsSearchSchema = z.object({
  tool: z.enum(TOOL_IDS).optional().catch(undefined),
});

export const Route = createFileRoute("/settings")({
  validateSearch: settingsSearchSchema,
  component: () => <SettingsPage tool={Route.useSearch().tool} />,
});
