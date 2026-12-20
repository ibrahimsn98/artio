import { zodResolver } from "@hookform/resolvers/zod";
import { useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { Controller, useForm } from "react-hook-form";
import { z } from "zod";
import { api, unwrap } from "@/api/client";
import { resourceQuery } from "@/api/queries";
import type { components } from "@/api/schema";
import { ErrorState } from "@/components/error-state";
import { OpConfirm } from "@/components/op-confirm";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Field, FieldError, FieldLabel } from "@/components/ui/field";
import { Input } from "@/components/ui/input";
import { Skeleton } from "@/components/ui/skeleton";
import { supports } from "@/lib/capabilities";
import { useReturnFocus } from "@/lib/use-return-focus";

type Tool = components["schemas"]["Tool"];
type CatalogEntry = components["schemas"]["CatalogEntry"];

// The catalog has no id: a plugin installs as name@marketplace.
const idOf = (e: CatalogEntry) => `${e.name}@${e.marketplace}`;

function InstallConfirm({
  tool,
  id,
  title,
  onBack,
  onDone,
  returnFocus,
}: {
  tool: Tool;
  id: string;
  title: string;
  onBack: () => void;
  onDone: () => void;
  returnFocus: (event: Event) => void;
}) {
  return (
    <OpConfirm
      tool={tool}
      tab="plugins"
      action="add"
      arg={id}
      request={async () =>
        unwrap(
          await api.POST("/tools/{tool}/plugins", {
            params: { path: { tool: tool.id } },
            body: { id },
          }),
        )
      }
      title={title}
      description={`Install ${id} into ${tool.name}.`}
      confirmLabel={title}
      onClose={onBack}
      onSuccess={onDone}
      returnFocus={returnFocus}
    />
  );
}

// Tools without marketplaces (Pi, OpenCode) install by package spec, e.g.
// npm:@scope/pkg or a git URL. The server validates further.
function hasControlOrSpace(s: string): boolean {
  return [...s].some((c) => {
    const n = c.codePointAt(0) ?? 0;
    return n <= 0x20 || n === 0x7f || /\s/.test(c);
  });
}

export const packageSchema = z.object({
  package: z
    .string()
    .min(1, "Required")
    .refine((v) => !v.startsWith("-"), "must not start with '-'")
    .refine((v) => !hasControlOrSpace(v), "must not contain whitespace"),
});

function PackageForm({
  onChoose,
  onCancel,
}: {
  onChoose: (id: string) => void;
  onCancel: () => void;
}) {
  const form = useForm<z.input<typeof packageSchema>>({
    resolver: zodResolver(packageSchema),
    defaultValues: { package: "" },
  });
  return (
    <form
      noValidate
      className="space-y-4"
      onSubmit={form.handleSubmit((v) => onChoose(v.package))}
    >
      <Controller
        name="package"
        control={form.control}
        render={({ field, fieldState }) => (
          <Field data-invalid={fieldState.invalid}>
            <FieldLabel htmlFor="plugin-package">Package</FieldLabel>
            <Input
              {...field}
              id="plugin-package"
              placeholder="npm:@scope/pkg or a git URL"
              aria-invalid={fieldState.invalid}
              autoComplete="off"
            />
            {fieldState.invalid ? (
              <FieldError errors={[fieldState.error]} />
            ) : null}
          </Field>
        )}
      />
      <DialogFooter>
        <Button type="button" variant="outline" onClick={onCancel}>
          Cancel
        </Button>
        <Button type="submit">Continue</Button>
      </DialogFooter>
    </form>
  );
}

type Choice = { id: string; title: string };

function CatalogPicker({
  tool,
  onChoose,
}: {
  tool: Tool;
  onChoose: (c: Choice) => void;
}) {
  const catalog = useQuery(resourceQuery(tool.id, "catalog"));
  const [q, setQ] = useState("");
  const needle = q.trim().toLowerCase();
  const entries = (catalog.data ?? []).filter(
    (e) =>
      !e.installed &&
      (needle === "" ||
        [e.name, e.marketplace, e.description, e.category].some((s) =>
          s.toLowerCase().includes(needle),
        )),
  );
  return (
    <>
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
          <ErrorState
            error={catalog.error}
            onRetry={() => void catalog.refetch()}
          />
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
              onClick={() =>
                onChoose({ id: idOf(e), title: `Install ${e.name}` })
              }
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
    </>
  );
}

// Install dialog: a catalog picker when the tool has marketplaces, otherwise
// a free-text package field. Either way it chains to a confirm of `add`.
// Mount it only while it is in use.
export function CatalogDialog({
  tool,
  onClose,
}: {
  tool: Tool;
  onClose: () => void;
}) {
  const [choice, setChoice] = useState<Choice | null>(null);
  const returnFocus = useReturnFocus();
  const byCatalog = supports(tool, "marketplaces", "list");

  return (
    <>
      <Dialog
        open={!choice}
        onOpenChange={(open) => {
          if (!open) onClose();
        }}
      >
        <DialogContent onCloseAutoFocus={returnFocus}>
          <DialogHeader>
            <DialogTitle>Install plugin</DialogTitle>
            <DialogDescription>
              {byCatalog
                ? `Plugins from ${tool.name}'s marketplaces that are not installed.`
                : `${tool.name} installs plugins by package.`}
            </DialogDescription>
          </DialogHeader>
          {byCatalog ? (
            <CatalogPicker tool={tool} onChoose={setChoice} />
          ) : (
            <PackageForm
              onChoose={(id) => setChoice({ id, title: `Install ${id}` })}
              onCancel={onClose}
            />
          )}
        </DialogContent>
      </Dialog>
      {choice ? (
        <InstallConfirm
          tool={tool}
          id={choice.id}
          title={choice.title}
          onBack={() => setChoice(null)}
          onDone={onClose}
          returnFocus={returnFocus}
        />
      ) : null}
    </>
  );
}
