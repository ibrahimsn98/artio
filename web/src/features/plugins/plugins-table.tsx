import { useQuery } from "@tanstack/react-query";
import {
  CircleArrowUpIcon,
  PlusIcon,
  PuzzleIcon,
  Trash2Icon,
} from "lucide-react";
import { useState } from "react";
import { api, unwrap } from "@/api/client";
import { resourceQuery, updatesQuery } from "@/api/queries";
import type { components } from "@/api/schema";
import { DataTable, type Facet } from "@/components/data-table";
import { EmptyState } from "@/components/empty-state";
import { ErrorState } from "@/components/error-state";
import { OpConfirm } from "@/components/op-confirm";
import type { RowAction } from "@/components/row-actions";
import type { TabViewProps } from "@/components/tab-views";
import { Button } from "@/components/ui/button";
import { supports } from "@/lib/capabilities";
import { CatalogDialog } from "./catalog-dialog";
import { type Plugin, pluginColumns } from "./columns";
import { PluginSheet } from "./plugin-sheet";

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

// Whether a tool's catalog says what its plugins do and is quick to read.
// Pi and OpenCode have no catalog. Codex runs its own command for it, once per
// marketplace, and leaves the descriptions out.
const CATALOG_DESCRIBES: Record<Tool["id"], boolean> = {
  "claude-code": true,
  codex: false,
  omp: true,
  opencode: false,
  pi: false,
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
  const copy = COPY[op];
  // A remote plugin lives in the user's account with the tool's vendor.
  const where =
    op === "remove" && plugin.remote
      ? ` It comes from your account online, so ${tool.name} removes it there.`
      : "";
  return (
    <OpConfirm
      tool={tool}
      tab="plugins"
      action={op}
      arg={plugin.id}
      request={async () => {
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
      }}
      title={copy.title}
      description={`${copy.verb} ${plugin.id} in ${tool.name}.${where}`}
      destructive={op === "remove"}
      confirmLabel={copy.confirm}
      onClose={onClose}
    />
  );
}

export function PluginsTable({ tool, search, onSearchChange }: TabViewProps) {
  const query = useQuery(resourceQuery(tool.id, "plugins"));
  const updates = useQuery(updatesQuery());
  // The table does without descriptions when the catalog cannot be read.
  const catalog = useQuery({
    ...resourceQuery(tool.id, "catalog"),
    enabled: CATALOG_DESCRIBES[tool.id],
  });
  const [installing, setInstalling] = useState(false);
  const [active, setActive] = useState<{ p: Plugin; op: Op } | null>(null);
  const [viewing, setViewing] = useState<string | null>(null);

  if (query.isError)
    return (
      <ErrorState error={query.error} onRetry={() => void query.refetch()} />
    );

  const plugins = query.data ?? [];
  const reported = new Map(
    (updates.data?.items ?? [])
      .filter((i) => i.tool === tool.id && i.kind === "plugin")
      .map((i) => [i.ref, i]),
  );
  const entries = new Map(
    (catalog.data ?? []).map((e) => [`${e.name}@${e.marketplace}`, e]),
  );
  // The badge is for a known update only.
  const availableFor = (p: Plugin) => {
    const u = reported.get(p.id);
    return u?.state === "available" ? u : undefined;
  };

  const canToggle =
    supports(tool, "plugins", "enable") && supports(tool, "plugins", "disable");

  // Like the CLI, update is offered unless the report says up to date: some
  // tools never know (Codex plugins from a Git marketplace stay unknown), and a
  // plugin missing from the report has not been checked. A read-only plugin
  // cannot be changed at all, and a remote one can only be uninstalled.
  const updateAction = (p: Plugin) =>
    !p.readOnly &&
    !p.remote &&
    reported.get(p.id)?.state !== "up-to-date" &&
    supports(tool, "plugins", "update")
      ? () => setActive({ p, op: "update" })
      : undefined;

  const removeAction = (p: Plugin) =>
    !p.readOnly && supports(tool, "plugins", "remove")
      ? () => setActive({ p, op: "remove" })
      : undefined;
  const toggleAction = (p: Plugin) =>
    canToggle && p.enabled !== undefined && !p.readOnly && !p.remote
      ? () => setActive({ p, op: p.enabled ? "disable" : "enable" })
      : undefined;

  const actionsFor = (p: Plugin): RowAction[] => {
    const actions: RowAction[] = [];
    const update = updateAction(p);
    if (update) {
      actions.push({
        label: "Update",
        icon: CircleArrowUpIcon,
        onSelect: update,
      });
    }
    const remove = removeAction(p);
    if (remove) {
      actions.push({
        label: "Uninstall",
        icon: Trash2Icon,
        destructive: true,
        onSelect: remove,
      });
    }
    return actions;
  };

  // From the list, so the sheet follows it, and closes once the plugin is gone.
  const viewed = plugins.find((p) => p.id === viewing);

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

  const install = supports(tool, "plugins", "add") ? (
    <Button onClick={() => setInstalling(true)}>
      <PlusIcon aria-hidden="true" />
      Install
    </Button>
  ) : null;

  return (
    <>
      <DataTable
        columns={pluginColumns({
          onOpen: (p) => setViewing(p.id),
          descriptionFor: (p) => entries.get(p.id)?.description,
          canToggle,
          onToggle: (p, enable) =>
            setActive({ p, op: enable ? "enable" : "disable" }),
          updateFor: availableFor,
          onUpdate: updateAction,
          actionsFor,
        })}
        data={plugins}
        isLoading={query.isPending}
        search={search}
        onSearchChange={onSearchChange}
        noun="plugin"
        facets={facets}
        // Not before the list is here: an empty one offers it in the middle, and
        // a button must not move away under the pointer.
        toolbar={query.data?.length ? install : null}
        emptyMessage={
          <EmptyState icon={PuzzleIcon} title="No plugins yet" action={install}>
            {`Plugins add commands, skills and servers to ${tool.name}.`}
          </EmptyState>
        }
      />
      {viewed ? (
        <PluginSheet
          tool={tool}
          plugin={viewed}
          entry={entries.get(viewed.id)}
          update={availableFor(viewed)}
          onUpdate={updateAction(viewed)}
          onToggle={toggleAction(viewed)}
          onRemove={removeAction(viewed)}
          onClose={() => setViewing(null)}
        />
      ) : null}
      {installing ? (
        <CatalogDialog tool={tool} onClose={() => setInstalling(false)} />
      ) : null}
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
