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
import {
  marketplaceSourceSchema,
  SOURCE_TYPES,
  SOURCES,
} from "./source-schema";

type Tool = components["schemas"]["Tool"];

type SourceForm = z.input<typeof marketplaceSourceSchema>;
type Source = components["schemas"]["MarketplaceSource"];

function AddConfirm({
  tool,
  source,
  onBack,
  onDone,
  returnFocus,
}: {
  tool: Tool;
  source: Source;
  onBack: () => void;
  onDone: () => void;
  returnFocus: (event: Event) => void;
}) {
  return (
    <OpConfirm
      tool={tool}
      tab="marketplaces"
      action="add"
      arg={source.value}
      gitRef={source.ref}
      request={async () =>
        unwrap(
          await api.POST("/tools/{tool}/marketplaces", {
            params: { path: { tool: tool.id } },
            body: { source },
          }),
        )
      }
      title="Add marketplace"
      description={`Add ${source.value} to ${tool.name}.`}
      confirmLabel="Add"
      onClose={onBack}
      onSuccess={onDone}
      returnFocus={returnFocus}
    />
  );
}

// Mount it only while it is in use; it starts from fresh values each time.
export function AddMarketplaceDialog({
  tool,
  onClose,
}: {
  tool: Tool;
  onClose: () => void;
}) {
  const [source, setSource] = useState<Source | null>(null);
  const returnFocus = useReturnFocus();
  const form = useForm<SourceForm>({
    resolver: zodResolver(marketplaceSourceSchema),
    defaultValues: { type: "github", value: "", ref: "" },
  });
  const type = useWatch({ control: form.control, name: "type" });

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
            onSubmit={form.handleSubmit((v) =>
              setSource({
                type: v.type,
                value: v.value,
                ...(v.ref ? { ref: v.ref } : {}),
              }),
            )}
            className="space-y-4"
          >
            <DialogHeader>
              <DialogTitle>Add marketplace</DialogTitle>
              <DialogDescription>
                Register a plugin marketplace with {tool.name}.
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
                        // A folder has no branch, and loses the field.
                        if (v === "local") form.setValue("ref", "");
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
              {takesRef(tool) && type !== "local" ? (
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
        <AddConfirm
          tool={tool}
          source={source}
          onBack={() => setSource(null)}
          onDone={onClose}
          returnFocus={returnFocus}
        />
      ) : null}
    </>
  );
}
