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
import { Revision } from "@/components/revision";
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
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Skeleton } from "@/components/ui/skeleton";
import { supports } from "@/lib/capabilities";
import { count } from "@/lib/plural";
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

// The select cannot hold an empty value, so this one stands for "no filter".
const ALL = "*";

function Entry({
  entry,
  onClick,
}: {
  entry: CatalogEntry;
  onClick: () => void;
}) {
  return (
    <button
      type="button"
      className="w-full space-y-1 px-4 py-3 text-left outline-none hover:bg-accent focus-visible:bg-accent focus-visible:ring-3 focus-visible:ring-ring/50 focus-visible:ring-inset"
      onClick={onClick}
    >
      <span className="flex flex-wrap items-baseline gap-x-2">
        <span className="font-medium wrap-anywhere">{entry.name}</span>{" "}
        {entry.version ? (
          <span className="text-xs text-muted-foreground">
            <Revision value={entry.version} />
          </span>
        ) : null}{" "}
        <span className="ml-auto text-xs text-muted-foreground">
          {entry.marketplace}
        </span>
      </span>{" "}
      <span className="line-clamp-2 wrap-anywhere text-muted-foreground">
        {entry.description}
      </span>
    </button>
  );
}

function CatalogPicker({
  tool,
  onChoose,
}: {
  tool: Tool;
  onChoose: (c: Choice) => void;
}) {
  const catalog = useQuery(resourceQuery(tool.id, "catalog"));
  const [q, setQ] = useState("");
  const [category, setCategory] = useState(ALL);
  if (catalog.isPending) return <Skeleton className="h-80 w-full" />;
  if (catalog.isError) {
    return (
      <ErrorState
        error={catalog.error}
        onRetry={() => void catalog.refetch()}
      />
    );
  }

  const available = catalog.data.filter((e) => !e.installed);
  if (available.length === 0) {
    return (
      <p className="py-8 text-center text-muted-foreground">
        {catalog.data.length === 0
          ? "No plugins to install. Add a marketplace that has some."
          : "Every plugin from your marketplaces is installed."}
      </p>
    );
  }

  const categories = [
    ...new Set(available.map((e) => e.category).filter(Boolean)),
  ].sort();
  const needle = q.trim().toLowerCase();
  const entries = available.filter(
    (e) =>
      (category === ALL || e.category === category) &&
      [e.name, e.marketplace, e.description, e.category].some((s) =>
        s.toLowerCase().includes(needle),
      ),
  );
  return (
    <>
      <div className="flex flex-col gap-2 sm:flex-row">
        <Input
          type="search"
          aria-label="Search catalog"
          placeholder="Search catalog"
          value={q}
          onChange={(e) => setQ(e.target.value)}
        />
        {categories.length > 1 ? (
          <Select value={category} onValueChange={setCategory}>
            <SelectTrigger aria-label="Category" className="w-full sm:w-48">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value={ALL}>All categories</SelectItem>
              {categories.map((c) => (
                <SelectItem key={c} value={c}>
                  {c}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        ) : null}
      </div>
      <div className="h-96 max-h-[50svh] divide-y overflow-y-auto rounded-lg border">
        {entries.length === 0 ? (
          <div className="space-y-2 p-8 text-center text-muted-foreground">
            <p>No plugins match.</p>
            <Button
              variant="outline"
              size="sm"
              onClick={() => {
                setQ("");
                setCategory(ALL);
              }}
            >
              Clear filters
            </Button>
          </div>
        ) : (
          entries.map((e) => (
            <Entry
              key={idOf(e)}
              entry={e}
              onClick={() =>
                onChoose({ id: idOf(e), title: `Install ${e.name}` })
              }
            />
          ))
        )}
      </div>
      <p role="status" className="text-muted-foreground">
        {entries.length === available.length
          ? count(available.length, "plugin")
          : `${entries.length} of ${count(available.length, "plugin")}`}
      </p>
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
        <DialogContent
          onCloseAutoFocus={returnFocus}
          className={byCatalog ? "gap-4 sm:max-w-2xl" : undefined}
        >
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
