import { useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { api, unwrap } from "@/api/client";
import { useOpMutation } from "@/api/mutations";
import { resourceQuery } from "@/api/queries";
import type { components } from "@/api/schema";
import { ConfirmActionDialog } from "@/components/confirm-action-dialog";
import { DataTable } from "@/components/data-table";
import { ErrorState } from "@/components/error-state";
import type { RowAction } from "@/components/row-actions";
import type { TabViewProps } from "@/components/tab-views";
import { supports, targetFor } from "@/lib/capabilities";
import { type Skill, skillColumns } from "./columns";
import { SkillSheet } from "./skill-sheet";

type Tool = components["schemas"]["Tool"];
type Op = "remove" | "update";

function SkillActionDialog({
  tool,
  skill,
  op,
  onClose,
}: {
  tool: Tool;
  skill: Skill;
  op: Op;
  onClose: () => void;
}) {
  const path = { tool: tool.id, name: skill.name };
  const mutation = useOpMutation<void>({
    toolId: tool.id,
    kind: "skills",
    toolName: tool.name,
    mutationFn: async () =>
      op === "remove"
        ? unwrap(
            await api.DELETE("/tools/{tool}/skills/{name}", {
              params: { path },
            }),
          )
        : unwrap(
            await api.POST("/tools/{tool}/skills/{name}/update", {
              params: { path },
            }),
          ),
  });
  const description =
    op === "update"
      ? `Update ${skill.name} for ${tool.name}.`
      : skill.origin === "shared"
        ? "Removes the link; the shared skill stays in ~/.agents/skills."
        : `Delete ${skill.name} from ${tool.name}.`;
  return (
    <ConfirmActionDialog
      open
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
      title={op === "update" ? "Update skill" : "Delete skill"}
      description={description}
      destructive={op === "remove"}
      confirmLabel={op === "update" ? "Update" : "Delete"}
      mutation={mutation}
      {...targetFor(tool, "skills", op, { name: skill.name })}
    />
  );
}

export function SkillsTable({ tool, search, onSearchChange }: TabViewProps) {
  const query = useQuery(resourceQuery(tool.id, "skills"));
  const [viewing, setViewing] = useState<string | null>(null);
  const [active, setActive] = useState<{ s: Skill; op: Op } | null>(null);

  if (query.isError) return <ErrorState error={query.error} />;

  const actionsFor = (s: Skill): RowAction[] => {
    const actions: RowAction[] = [];
    if (supports(tool, "skills", "view")) {
      actions.push({ label: "View", onSelect: () => setViewing(s.name) });
    }
    if (s.origin === "shared" && supports(tool, "skills", "update")) {
      actions.push({
        label: "Update",
        onSelect: () => setActive({ s, op: "update" }),
      });
    }
    if (!s.readOnly && supports(tool, "skills", "remove")) {
      actions.push({
        label: "Delete",
        destructive: true,
        onSelect: () => setActive({ s, op: "remove" }),
      });
    }
    return actions;
  };

  return (
    <>
      <DataTable
        columns={skillColumns(actionsFor)}
        data={(query.data as Skill[] | undefined) ?? []}
        isLoading={query.isPending}
        search={search}
        onSearchChange={onSearchChange}
        globalFilterPlaceholder="Filter skills"
      />
      {viewing ? (
        <SkillSheet
          toolId={tool.id}
          name={viewing}
          onClose={() => setViewing(null)}
        />
      ) : null}
      {active ? (
        <SkillActionDialog
          tool={tool}
          skill={active.s}
          op={active.op}
          onClose={() => setActive(null)}
        />
      ) : null}
    </>
  );
}
