import { useQuery } from "@tanstack/react-query";
import {
  CircleArrowUpIcon,
  EyeIcon,
  SparklesIcon,
  Trash2Icon,
} from "lucide-react";
import { lazy, Suspense, useState } from "react";
import { api, unwrap } from "@/api/client";
import { resourceQuery } from "@/api/queries";
import type { components } from "@/api/schema";
import { DataTable, type Facet } from "@/components/data-table";
import { EmptyState } from "@/components/empty-state";
import { ErrorState } from "@/components/error-state";
import { OpConfirm } from "@/components/op-confirm";
import type { RowAction } from "@/components/row-actions";
import type { TabViewProps } from "@/components/tab-views";
import { supports } from "@/lib/capabilities";
import { ORIGIN_LABELS, ORIGINS, type Skill, skillColumns } from "./columns";
import { SHARED_SKILL_WARNING } from "./copy";
import { recordsUse } from "./last-used";

// The sheet pulls in react-markdown and remark-gfm, so load it on first open.
const SkillSheet = lazy(() =>
  import("./skill-sheet").then((m) => ({ default: m.SkillSheet })),
);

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
  const description =
    op === "update"
      ? skill.origin === "shared"
        ? `Update ${skill.name} for ${tool.name}. ${SHARED_SKILL_WARNING}`
        : `Update ${skill.name} for ${tool.name}.`
      : skill.origin === "shared"
        ? "Removes the link; the shared skill stays in ~/.agents/skills."
        : `Delete ${skill.name} from ${tool.name}.`;
  return (
    <OpConfirm
      tool={tool}
      tab="skills"
      action={op}
      arg={skill.name}
      deletes={op === "remove" ? skill.path : undefined}
      request={async () =>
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
            )
      }
      title={op === "update" ? "Update skill" : "Delete skill"}
      description={description}
      destructive={op === "remove"}
      confirmLabel={op === "update" ? "Update" : "Delete"}
      onClose={onClose}
    />
  );
}

export function SkillsTable({ tool, search, onSearchChange }: TabViewProps) {
  const query = useQuery(resourceQuery(tool.id, "skills"));
  const [viewing, setViewing] = useState<Skill | null>(null);
  const [active, setActive] = useState<{ s: Skill; op: Op } | null>(null);

  if (query.isError)
    return (
      <ErrorState error={query.error} onRetry={() => void query.refetch()} />
    );

  const skills = query.data ?? [];

  const canView = supports(tool, "skills", "view");
  const withLastUsed = recordsUse(skills);
  const actionsFor = (s: Skill): RowAction[] => {
    const actions: RowAction[] = [];
    if (canView) {
      actions.push({
        label: "View",
        icon: EyeIcon,
        onSelect: () => setViewing(s),
      });
    }
    if (s.origin === "shared" && supports(tool, "skills", "update")) {
      actions.push({
        label: "Update",
        icon: CircleArrowUpIcon,
        onSelect: () => setActive({ s, op: "update" }),
      });
    }
    if (!s.readOnly && supports(tool, "skills", "remove")) {
      actions.push({
        label: "Delete",
        icon: Trash2Icon,
        destructive: true,
        onSelect: () => setActive({ s, op: "remove" }),
      });
    }
    return actions;
  };

  const facets: Facet[] = [
    {
      columnId: "origin",
      title: "Origin",
      options: ORIGINS.filter((o) => skills.some((s) => s.origin === o)).map(
        (o) => ({ label: ORIGIN_LABELS[o], value: o }),
      ),
    },
  ];

  return (
    <>
      <DataTable
        columns={skillColumns({
          onOpen: canView ? setViewing : undefined,
          withLastUsed,
          actionsFor,
        })}
        data={skills}
        isLoading={query.isPending}
        search={search}
        onSearchChange={onSearchChange}
        noun="skill"
        facets={facets}
        emptyMessage={
          <EmptyState icon={SparklesIcon} title="No skills yet">
            {`Skills are instructions that ${tool.name} reads when a task needs them. They show up here once they are installed.`}
          </EmptyState>
        }
      />
      {viewing ? (
        <Suspense fallback={null}>
          <SkillSheet
            toolId={tool.id}
            skill={viewing}
            withLastUsed={withLastUsed}
            onClose={() => setViewing(null)}
          />
        </Suspense>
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
