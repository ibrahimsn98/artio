import { useQuery } from "@tanstack/react-query";
import {
  ArrowRightLeftIcon,
  CircleArrowUpIcon,
  PlusIcon,
  StoreIcon,
  Trash2Icon,
} from "lucide-react";
import { useState } from "react";
import { api, unwrap } from "@/api/client";
import { resourceQuery } from "@/api/queries";
import type { components } from "@/api/schema";
import { DataTable } from "@/components/data-table";
import { EmptyState } from "@/components/empty-state";
import { ErrorState } from "@/components/error-state";
import { OpConfirm } from "@/components/op-confirm";
import type { RowAction } from "@/components/row-actions";
import type { TabViewProps } from "@/components/tab-views";
import { Button } from "@/components/ui/button";
import { supports } from "@/lib/capabilities";
import { type Marketplace, marketplaceColumns } from "./columns";
import { MarketplaceFormDialog } from "./marketplace-form-dialog";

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
  const [moving, setMoving] = useState<Marketplace | null>(null);

  if (query.isError)
    return (
      <ErrorState error={query.error} onRetry={() => void query.refetch()} />
    );

  const actionsFor = (m: Marketplace): RowAction[] => {
    const actions: RowAction[] = [];
    if (supports(tool, "marketplaces", "update")) {
      actions.push({
        label: "Update",
        icon: CircleArrowUpIcon,
        onSelect: () => setActive({ m, op: "update" }),
      });
    }
    if (supports(tool, "marketplaces", "edit")) {
      actions.push({
        label: "Change source",
        icon: ArrowRightLeftIcon,
        onSelect: () => setMoving(m),
      });
    }
    if (supports(tool, "marketplaces", "remove")) {
      actions.push({
        label: "Remove",
        icon: Trash2Icon,
        destructive: true,
        onSelect: () => setActive({ m, op: "remove" }),
      });
    }
    return actions;
  };

  const add = supports(tool, "marketplaces", "add") ? (
    <Button onClick={() => setAdding(true)}>
      <PlusIcon aria-hidden="true" />
      Add marketplace
    </Button>
  ) : null;

  return (
    <>
      <DataTable
        columns={marketplaceColumns(actionsFor)}
        data={query.data ?? []}
        isLoading={query.isPending}
        search={search}
        onSearchChange={onSearchChange}
        noun="marketplace"
        // Not before the list is here: an empty one offers it in the middle, and
        // a button must not move away under the pointer.
        toolbar={query.data?.length ? add : null}
        emptyMessage={
          <EmptyState icon={StoreIcon} title="No marketplaces yet" action={add}>
            {`A marketplace is a list of plugins that ${tool.name} can install.`}
          </EmptyState>
        }
      />
      {adding ? (
        <MarketplaceFormDialog tool={tool} onClose={() => setAdding(false)} />
      ) : null}
      {moving ? (
        <MarketplaceFormDialog
          tool={tool}
          marketplace={moving}
          onClose={() => setMoving(null)}
        />
      ) : null}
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
