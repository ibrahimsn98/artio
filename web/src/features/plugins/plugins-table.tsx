import { useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { api, unwrap } from "@/api/client";
import { useOpMutation } from "@/api/mutations";
import { resourceQuery, updatesQuery } from "@/api/queries";
import type { components } from "@/api/schema";
import { ConfirmActionDialog } from "@/components/confirm-action-dialog";
import { DataTable, type Facet } from "@/components/data-table";
import { ErrorState } from "@/components/error-state";
import type { RowAction } from "@/components/row-actions";
import type { TabViewProps } from "@/components/tab-views";
import { Button } from "@/components/ui/button";
import { supports, targetFor } from "@/lib/capabilities";
import { CatalogDialog } from "./catalog-dialog";
import { type Plugin, pluginColumns } from "./columns";

type Tool = components["schemas"]["Tool"];
type Op = "enable" | "disable" | "update" | "remove";

const COPY: Record<Op, { title: string; confirm: string; verb: string }> = {
  enable: { title: "Enable plugin", confirm: "Enable", verb: "Enable" },
  disable: { title: "Disable plugin", confirm: "Disable", verb: "Disable" },
  update: { title: "Update plugin", confirm: "Update", verb: "Update" },
  remove: {
    title: "Uninstall plugin",
    confirm: "Uninstall",
    verb: "Uninstall",
  },
};

function PluginActionDialog({
  tool,
  plugin,
  op,
  onClose,
}: {
  tool: Tool;
  plugin: Plugin;
  op: Op;
  onClose: () => void;
}) {
  const path = { tool: tool.id, id: plugin.id };
  const mutation = useOpMutation<void>({
    toolId: tool.id,
    kind: "plugins",
    toolName: tool.name,
    mutationFn: async () => {
      switch (op) {
        case "enable":
          return unwrap(
            await api.POST("/tools/{tool}/plugins/{id}/enable", {
              params: { path },
            }),
          );
        case "disable":
          return unwrap(
            await api.POST("/tools/{tool}/plugins/{id}/disable", {
              params: { path },
            }),
          );
        case "update":
          return unwrap(
            await api.POST("/tools/{tool}/plugins/{id}/update", {
              params: { path },
            }),
          );
        case "remove":
          return unwrap(
            await api.DELETE("/tools/{tool}/plugins/{id}", {
              params: { path },
            }),
          );
      }
    },
  });
  const copy = COPY[op];
  return (
    <ConfirmActionDialog
      open
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
      title={copy.title}
      description={`${copy.verb} ${plugin.id} in ${tool.name}.`}
      destructive={op === "remove"}
      confirmLabel={copy.confirm}
      mutation={mutation}
      {...targetFor(tool, "plugins", op, { id: plugin.id })}
    />
  );
}

export function PluginsTable({ tool, search, onSearchChange }: TabViewProps) {
  const query = useQuery(resourceQuery(tool.id, "plugins"));
  const updates = useQuery(updatesQuery());
  const [installing, setInstalling] = useState(false);
  const [active, setActive] = useState<{ p: Plugin; op: Op } | null>(null);

  if (query.isError) return <ErrorState error={query.error} />;

  const plugins = (query.data as Plugin[] | undefined) ?? [];
  const available = new Map(
    (updates.data?.items ?? [])
      .filter(
        (i) =>
          i.tool === tool.id && i.kind === "plugin" && i.state === "available",
      )
      .map((i) => [i.ref, i]),
  );

  const canToggle =
    supports(tool, "plugins", "enable") && supports(tool, "plugins", "disable");

  const actionsFor = (p: Plugin): RowAction[] => {
    const actions: RowAction[] = [];
    if (available.has(p.id) && supports(tool, "plugins", "update")) {
      actions.push({
        label: "Update",
        onSelect: () => setActive({ p, op: "update" }),
      });
    }
    if (!p.readOnly && supports(tool, "plugins", "remove")) {
      actions.push({
        label: "Uninstall",
        destructive: true,
        onSelect: () => setActive({ p, op: "remove" }),
      });
    }
    return actions;
  };

  const facets: Facet[] = [
    {
      columnId: "marketplace",
      title: "Marketplace",
      options: [...new Set(plugins.map((p) => p.marketplace))]
        .sort()
        .map((m) => ({ label: m, value: m })),
    },
    {
      columnId: "enabled",
      title: "Enabled",
      options: [
        { label: "Enabled", value: "yes" },
        { label: "Disabled", value: "no" },
      ],
    },
    {
      columnId: "updates",
      title: "Updates",
      options: [{ label: "Updates only", value: "yes" }],
    },
  ];

  return (
    <>
      <DataTable
        columns={pluginColumns({
          canToggle,
          onToggle: (p, enable) =>
            setActive({ p, op: enable ? "enable" : "disable" }),
          updateFor: (p) => available.get(p.id),
          actionsFor,
        })}
        data={plugins}
        isLoading={query.isPending}
        search={search}
        onSearchChange={onSearchChange}
        globalFilterPlaceholder="Filter plugins"
        facets={facets}
        toolbar={
          supports(tool, "plugins", "add") ? (
            <Button onClick={() => setInstalling(true)}>Install</Button>
          ) : null
        }
      />
      <CatalogDialog
        tool={tool}
        open={installing}
        onOpenChange={setInstalling}
      />
      {active ? (
        <PluginActionDialog
          tool={tool}
          plugin={active.p}
          op={active.op}
          onClose={() => setActive(null)}
        />
      ) : null}
    </>
  );
}
