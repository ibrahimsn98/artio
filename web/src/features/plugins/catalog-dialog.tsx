import { useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { api, unwrap } from "@/api/client";
import { useOpMutation } from "@/api/mutations";
import { resourceQuery } from "@/api/queries";
import type { components } from "@/api/schema";
import { ConfirmActionDialog } from "@/components/confirm-action-dialog";
import { ErrorState } from "@/components/error-state";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Skeleton } from "@/components/ui/skeleton";
import { targetFor } from "@/lib/capabilities";

type Tool = components["schemas"]["Tool"];
type CatalogEntry = components["schemas"]["CatalogEntry"];

// The catalog has no id: a plugin installs as name@marketplace.
const idOf = (e: CatalogEntry) => `${e.name}@${e.marketplace}`;

function InstallConfirm({
  tool,
  entry,
  onBack,
  onDone,
}: {
  tool: Tool;
  entry: CatalogEntry;
  onBack: () => void;
  onDone: () => void;
}) {
  const id = idOf(entry);
  const mutation = useOpMutation<void>({
    toolId: tool.id,
    kind: "plugins",
    toolName: tool.name,
    mutationFn: async () =>
      unwrap(
        await api.POST("/tools/{tool}/plugins", {
          params: { path: { tool: tool.id } },
          body: { id },
        }),
      ),
  });
  return (
    <ConfirmActionDialog
      open
      onOpenChange={(open) => {
        if (open) return;
        if (mutation.isSuccess) onDone();
        else onBack();
      }}
      title={`Install ${entry.name}`}
      description={`Install ${id} into ${tool.name}.`}
      confirmLabel={`Install ${entry.name}`}
      mutation={mutation}
      {...targetFor(tool, "plugins", "add", { id })}
    />
  );
}

export function CatalogDialog({
  tool,
  open,
  onOpenChange,
}: {
  tool: Tool;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}) {
  const catalog = useQuery({
    ...resourceQuery(tool.id, "catalog"),
    enabled: open,
  });
  const [q, setQ] = useState("");
  const [choice, setChoice] = useState<CatalogEntry | null>(null);

  const close = () => {
    setChoice(null);
    setQ("");
    onOpenChange(false);
  };

  const needle = q.trim().toLowerCase();
  const entries = ((catalog.data ?? []) as CatalogEntry[]).filter(
    (e) =>
      !e.installed &&
      (needle === "" ||
        [e.name, e.marketplace, e.description, e.category].some((s) =>
          s.toLowerCase().includes(needle),
        )),
  );

  return (
    <>
      <Dialog
        open={open && !choice}
        onOpenChange={(o) => {
          if (!o) close();
        }}
      >
        <DialogContent>
          <DialogHeader>
            <DialogTitle>Install plugin</DialogTitle>
            <DialogDescription>
              Plugins from {tool.name}'s marketplaces that are not installed.
            </DialogDescription>
          </DialogHeader>
          <Input
            type="search"
            aria-label="Search catalog"
            placeholder="Search catalog"
            value={q}
            onChange={(e) => setQ(e.target.value)}
          />
          <div className="max-h-80 space-y-1 overflow-auto">
            {catalog.isPending ? (
              <Skeleton className="h-16 w-full" />
            ) : catalog.isError ? (
              <ErrorState error={catalog.error} />
            ) : entries.length === 0 ? (
              <p className="p-4 text-center text-sm text-muted-foreground">
                No plugins to install.
              </p>
            ) : (
              entries.map((e) => (
                <button
                  type="button"
                  key={idOf(e)}
                  className="w-full rounded-md border p-2 text-left text-sm hover:bg-muted"
                  onClick={() => setChoice(e)}
                >
                  <span className="font-medium">{e.name}</span>{" "}
                  <span className="text-muted-foreground">{e.marketplace}</span>
                  <span className="block text-muted-foreground">
                    {e.description}
                  </span>
                </button>
              ))
            )}
          </div>
        </DialogContent>
      </Dialog>
      {open && choice ? (
        <InstallConfirm
          tool={tool}
          entry={choice}
          onBack={() => setChoice(null)}
          onDone={close}
        />
      ) : null}
    </>
  );
}
