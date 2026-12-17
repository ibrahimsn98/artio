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
import { AddMarketplaceDialog } from "./add-marketplace-dialog";
import { type Marketplace, marketplaceColumns } from "./columns";

type Tool = components["schemas"]["Tool"];
type Op = "update" | "remove";

function MarketplaceActionDialog({
  tool,
  marketplace,
  op,
  onClose,
}: {
  tool: Tool;
  marketplace: Marketplace;
  op: Op;
  onClose: () => void;
}) {
  const path = { tool: tool.id, name: marketplace.name };
  const remove = op === "remove";
  return (
    <OpConfirm
      tool={tool}
      tab="marketplaces"
      action={op}
      arg={marketplace.name}
      request={async () =>
        remove
          ? unwrap(
              await api.DELETE("/tools/{tool}/marketplaces/{name}", {
                params: { path },
              }),
            )
          : unwrap(
              await api.POST("/tools/{tool}/marketplaces/{name}/update", {
                params: { path },
              }),
            )
      }
      title={remove ? "Remove marketplace" : "Update marketplace"}
      description={`${remove ? "Remove" : "Update"} ${marketplace.name} ${remove ? "from" : "for"} ${tool.name}.`}
      destructive={remove}
      confirmLabel={remove ? "Remove" : "Update"}
      onClose={onClose}
    />
  );
}

export function MarketplacesTable({
  tool,
  search,
  onSearchChange,
}: TabViewProps) {
  const query = useQuery(resourceQuery(tool.id, "marketplaces"));
  const [adding, setAdding] = useState(false);
  const [active, setActive] = useState<{ m: Marketplace; op: Op } | null>(null);

  if (query.isError) return <ErrorState error={query.error} />;

  const actionsFor = (m: Marketplace): RowAction[] => {
    const actions: RowAction[] = [];
    if (supports(tool, "marketplaces", "update")) {
      actions.push({
        label: "Update",
        onSelect: () => setActive({ m, op: "update" }),
      });
    }
    if (supports(tool, "marketplaces", "remove")) {
      actions.push({
        label: "Remove",
        destructive: true,
        onSelect: () => setActive({ m, op: "remove" }),
      });
    }
    return actions;
  };

  return (
    <>
      <DataTable
        columns={marketplaceColumns(actionsFor)}
        // resourceQuery is keyed by kind at runtime, so its data type is the union.
        data={(query.data as Marketplace[] | undefined) ?? []}
        isLoading={query.isPending}
        search={search}
        onSearchChange={onSearchChange}
        globalFilterPlaceholder="Filter marketplaces"
        toolbar={
          supports(tool, "marketplaces", "add") ? (
            <Button onClick={() => setAdding(true)}>Add marketplace</Button>
          ) : null
        }
      />
      <AddMarketplaceDialog
        tool={tool}
        open={adding}
        onOpenChange={setAdding}
      />
      {active ? (
        <MarketplaceActionDialog
          tool={tool}
          marketplace={active.m}
          op={active.op}
          onClose={() => setActive(null)}
        />
      ) : null}
    </>
  );
}
