import { zodResolver } from "@hookform/resolvers/zod";
import { useState } from "react";
import { Controller, useForm, useWatch } from "react-hook-form";
import type { z } from "zod";
import { api, unwrap } from "@/api/client";
import type { components } from "@/api/schema";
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
import {
  Field,
  FieldError,
  FieldGroup,
  FieldLabel,
} from "@/components/ui/field";
import { Input } from "@/components/ui/input";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { takesRef } from "@/lib/capabilities";
import { useReturnFocus } from "@/lib/use-return-focus";
import type { Marketplace } from "./columns";
import {
  type marketplaceSourceSchema,
  SOURCE_TYPES,
  SOURCES,
  type SourceType,
  sourceSchema,
} from "./source-schema";

type Tool = components["schemas"]["Tool"];

type SourceForm = z.input<typeof marketplaceSourceSchema>;
type Source = components["schemas"]["MarketplaceSource"];

const EMPTY: SourceForm = { type: "github", value: "", ref: "" };

function isSourceType(t: string): t is SourceType {
  return (SOURCE_TYPES as readonly string[]).includes(t);
}

// The form starts from the source a marketplace has, or from nothing when
// artio cannot read it ("unknown"), as the form has no such type.
function fromSource(s: Source): SourceForm {
  return isSourceType(s.type)
    ? { type: s.type, value: s.value, ref: s.ref ?? "" }
    : EMPTY;
}

// Only an exact match: the server decides what else is the same source.
function sameSource(a: Source, b: Source): boolean {
  return (
    a.type === b.type && a.value === b.value && (a.ref ?? "") === (b.ref ?? "")
  );
}

// Where a move takes a marketplace, as its confirmation says it: a new branch is
// named, and so is the one it leaves for the default branch.
function moveTarget(from: Source, to: Source): string {
  if (to.ref) return `${to.value} at ${to.ref}`;
  if (from.ref) {
    return `${to.value}, on its default branch instead of ${from.ref}`;
  }
  return to.value;
}

function SourceConfirm({
  tool,
  marketplace,
  source,
  onBack,
  onDone,
  returnFocus,
}: {
  tool: Tool;
  marketplace?: Marketplace;
  source: Source;
  onBack: () => void;
  onDone: () => void;
  returnFocus: (event: Event) => void;
}) {
  return (
    <OpConfirm
      tool={tool}
      tab="marketplaces"
      action={marketplace ? "edit" : "add"}
      arg={source.value}
      gitRef={source.ref}
      name={marketplace?.name}
      request={async () =>
        marketplace
          ? unwrap(
              await api.PUT("/tools/{tool}/marketplaces/{name}/source", {
                params: { path: { tool: tool.id, name: marketplace.name } },
                body: { source },
              }),
            )
          : unwrap(
              await api.POST("/tools/{tool}/marketplaces", {
                params: { path: { tool: tool.id } },
                body: { source },
              }),
            )
      }
      title={marketplace ? "Change source" : "Add marketplace"}
      description={
        marketplace
          ? `Move ${marketplace.name} in ${tool.name} to ${moveTarget(marketplace.source, source)}.`
          : `Add ${source.value} to ${tool.name}.`
      }
      confirmLabel={marketplace ? "Change source" : "Add"}
      onClose={onBack}
      onSuccess={onDone}
      returnFocus={returnFocus}
    />
  );
}

// Adds a marketplace, or, given one, moves it to a new source.
// Mount it only while it is in use; it starts from fresh values each time.
export function MarketplaceFormDialog({
  tool,
  marketplace,
  onClose,
}: {
  tool: Tool;
  marketplace?: Marketplace;
  onClose: () => void;
}) {
  const [source, setSource] = useState<Source | null>(null);
  const returnFocus = useReturnFocus();
  // Moving has its own command, which need not have a place for a branch.
  const branchField = takesRef(tool, marketplace ? "edit" : "add");
  const form = useForm<SourceForm>({
    resolver: zodResolver(sourceSchema(branchField)),
    defaultValues: marketplace ? fromSource(marketplace.source) : EMPTY,
  });
  const type = useWatch({ control: form.control, name: "type" });
  // Only a repository has a branch: a marketplace.json address or a folder
  // doesn't.
  const withRef = branchField && (type === "github" || type === "git");

  return (
    <>
      <Dialog
        open={!source}
        onOpenChange={(open) => {
          if (!open) onClose();
        }}
      >
        <DialogContent onCloseAutoFocus={returnFocus}>
          <form
            noValidate
            onSubmit={form.handleSubmit((v) => {
              const next: Source = {
                type: v.type,
                value: v.value,
                ...(withRef && v.ref ? { ref: v.ref } : {}),
              };
              if (marketplace && sameSource(next, marketplace.source)) {
                form.setError("value", {
                  message: "This is the source it has now.",
                });
                return;
              }
              setSource(next);
            })}
            className="space-y-4"
          >
            <DialogHeader>
              <DialogTitle>
                {marketplace
                  ? `Change the source of ${marketplace.name}`
                  : "Add marketplace"}
              </DialogTitle>
              <DialogDescription>
                {marketplace
                  ? `Use this when its repository moved${takesRef(tool, "edit") ? ", or to follow another branch" : ""}. Its plugins stay installed.`
                  : `Register a plugin marketplace with ${tool.name}.`}
              </DialogDescription>
            </DialogHeader>
            <FieldGroup>
              <Controller
                name="type"
                control={form.control}
                render={({ field }) => (
                  <Field>
                    <FieldLabel htmlFor="mkt-type">Type</FieldLabel>
                    <Select
                      value={field.value}
                      onValueChange={(v) => {
                        field.onChange(v);
                        form.clearErrors(["value", "ref"]);
                        // A web address or a folder has no branch, and loses
                        // the field.
                        if (v === "local" || v === "url") {
                          form.setValue("ref", "");
                        }
                      }}
                    >
                      <SelectTrigger id="mkt-type" className="w-full">
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        {SOURCE_TYPES.map((t) => (
                          <SelectItem key={t} value={t}>
                            {SOURCES[t].label}
                          </SelectItem>
                        ))}
                      </SelectContent>
                    </Select>
                  </Field>
                )}
              />
              <Controller
                name="value"
                control={form.control}
                render={({ field, fieldState }) => (
                  <Field data-invalid={fieldState.invalid}>
                    <FieldLabel htmlFor="mkt-value">Source</FieldLabel>
                    <Input
                      {...field}
                      id="mkt-value"
                      placeholder={SOURCES[type].example}
                      aria-invalid={fieldState.invalid}
                      autoComplete="off"
                    />
                    {fieldState.invalid ? (
                      <FieldError errors={[fieldState.error]} />
                    ) : null}
                  </Field>
                )}
              />
              {withRef ? (
                <Controller
                  name="ref"
                  control={form.control}
                  render={({ field, fieldState }) => (
                    <Field data-invalid={fieldState.invalid}>
                      <FieldLabel htmlFor="mkt-ref">
                        Branch, tag or commit (optional)
                      </FieldLabel>
                      <Input
                        {...field}
                        value={field.value ?? ""}
                        id="mkt-ref"
                        aria-invalid={fieldState.invalid}
                        autoComplete="off"
                      />
                      {fieldState.invalid ? (
                        <FieldError errors={[fieldState.error]} />
                      ) : null}
                    </Field>
                  )}
                />
              ) : null}
            </FieldGroup>
            <DialogFooter>
              <Button type="button" variant="outline" onClick={onClose}>
                Cancel
              </Button>
              <Button type="submit">Continue</Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>
      {source ? (
        <SourceConfirm
          tool={tool}
          marketplace={marketplace}
          source={source}
          onBack={() => setSource(null)}
          onDone={onClose}
          returnFocus={returnFocus}
        />
      ) : null}
    </>
  );
}
