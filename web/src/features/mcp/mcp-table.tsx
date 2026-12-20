import { useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { api, unwrap } from "@/api/client";
import { resourceQuery } from "@/api/queries";
import type { components } from "@/api/schema";
import { DataTable } from "@/components/data-table";
import { ErrorState } from "@/components/error-state";
import { OpConfirm } from "@/components/op-confirm";
import type { RowAction } from "@/components/row-actions";
import type { TabViewProps } from "@/components/tab-views";
import { Button } from "@/components/ui/button";
import { supports } from "@/lib/capabilities";
import { mcpColumns } from "./columns";
import { McpFormDialog } from "./mcp-form-dialog";
import type { McpServer } from "./mcp-schema";
import { RevealSheet } from "./reveal-sheet";

type Tool = components["schemas"]["Tool"];
type Op = "enable" | "disable" | "remove";

const COPY: Record<
  Op,
  { title: string; confirm: string; verb: string; destructive?: boolean }
> = {
  enable: { title: "Enable MCP server", confirm: "Enable", verb: "Enable" },
  disable: { title: "Disable MCP server", confirm: "Disable", verb: "Disable" },
  remove: {
    title: "Remove MCP server",
    confirm: "Remove",
    verb: "Remove",
    destructive: true,
  },
};

function McpActionDialog({
  tool,
  server,
  op,
  onClose,
}: {
  tool: Tool;
  server: McpServer;
  op: Op;
  onClose: () => void;
}) {
  const path = { tool: tool.id, name: server.name };
  const copy = COPY[op];
  return (
    <OpConfirm
      tool={tool}
      tab="mcp"
      action={op}
      arg={server.name}
      request={async () => {
        switch (op) {
          case "enable":
            return unwrap(
              await api.POST("/tools/{tool}/mcp-servers/{name}/enable", {
                params: { path },
              }),
            );
          case "disable":
            return unwrap(
              await api.POST("/tools/{tool}/mcp-servers/{name}/disable", {
                params: { path },
              }),
            );
          case "remove":
            return unwrap(
              await api.DELETE("/tools/{tool}/mcp-servers/{name}", {
                params: { path },
              }),
            );
        }
      }}
      title={copy.title}
      description={`${copy.verb} ${server.name} in ${tool.name}.`}
      destructive={copy.destructive}
      confirmLabel={copy.confirm}
      onClose={onClose}
    />
  );
}

export function McpTable({ tool, search, onSearchChange }: TabViewProps) {
  const query = useQuery(resourceQuery(tool.id, "mcp"));
  // `form` is null when closed, `{}` for add and `{ server }` for edit.
  const [form, setForm] = useState<{ server?: McpServer } | null>(null);
  const [active, setActive] = useState<{ s: McpServer; op: Op } | null>(null);
  const [revealing, setRevealing] = useState<string | null>(null);

  if (query.isError)
    return (
      <ErrorState error={query.error} onRetry={() => void query.refetch()} />
    );

  const canToggle =
    supports(tool, "mcp", "enable") && supports(tool, "mcp", "disable");

  const actionsFor = (s: McpServer): RowAction[] => {
    const actions: RowAction[] = [];
    if (supports(tool, "mcp", "edit")) {
      actions.push({ label: "Edit", onSelect: () => setForm({ server: s }) });
    }
    if (supports(tool, "mcp", "remove")) {
      actions.push({
        label: "Remove",
        destructive: true,
        onSelect: () => setActive({ s, op: "remove" }),
      });
    }
    actions.push({
      label: "Reveal secrets",
      onSelect: () => setRevealing(s.name),
    });
    return actions;
  };

  return (
    <>
      <DataTable
        columns={mcpColumns({
          canToggle,
          onToggle: (s, enable) =>
            setActive({ s, op: enable ? "enable" : "disable" }),
          actionsFor,
        })}
        data={query.data ?? []}
        isLoading={query.isPending}
        search={search}
        onSearchChange={onSearchChange}
        globalFilterPlaceholder="Filter MCP servers"
        toolbar={
          supports(tool, "mcp", "add") ? (
            <Button onClick={() => setForm({})}>Add MCP server</Button>
          ) : null
        }
      />
      {form ? (
        <McpFormDialog
          tool={tool}
          server={form.server}
          onClose={() => setForm(null)}
        />
      ) : null}
      {revealing ? (
        <RevealSheet
          toolId={tool.id}
          name={revealing}
          onClose={() => setRevealing(null)}
        />
      ) : null}
      {active ? (
        <McpActionDialog
          tool={tool}
          server={active.s}
          op={active.op}
          onClose={() => setActive(null)}
        />
      ) : null}
    </>
  );
}
