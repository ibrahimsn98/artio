import { zodResolver } from "@hookform/resolvers/zod";
import { useState } from "react";
import { Controller, useForm } from "react-hook-form";
import { z } from "zod";
import { api, unwrap } from "@/api/client";
import { useOpMutation } from "@/api/mutations";
import type { components } from "@/api/schema";
import { ConfirmActionDialog } from "@/components/confirm-action-dialog";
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
import { targetFor } from "@/lib/capabilities";

type Tool = components["schemas"]["Tool"];

// "unknown" is a read-only value reported for foreign sources; it is never
// something a user can add.
export const SOURCE_TYPES = ["github", "git", "url", "local"] as const;

// Mirrors MarketplaceSource.Validate in internal/domain/marketplace.go; the
// server stays the authority, this only saves a round trip.
const GITHUB_SEGMENT = /^[A-Za-z0-9_.-]+$/;

function githubSegment(s: string): boolean {
  return (
    s !== "" &&
    s !== "." &&
    s !== ".." &&
    !s.startsWith("-") &&
    GITHUB_SEGMENT.test(s)
  );
}

// A prefix alone (e.g. "https://") is not a value.
function hasAnyPrefix(s: string, ...prefixes: string[]): boolean {
  return prefixes.some((p) => s.length > p.length && s.startsWith(p));
}

// git@host:path
function scpLike(s: string): boolean {
  if (!s.startsWith("git@")) return false;
  const rest = s.slice("git@".length);
  const i = rest.indexOf(":");
  if (i < 0) return false;
  const host = rest.slice(0, i);
  const path = rest.slice(i + 1);
  return host !== "" && path !== "" && !host.includes("/");
}

function sourceError(
  type: (typeof SOURCE_TYPES)[number],
  value: string,
): string | undefined {
  if (value.startsWith("-")) return "must not start with '-'";
  switch (type) {
    case "github": {
      const i = value.indexOf("/");
      const owner = i < 0 ? "" : value.slice(0, i);
      const repo = i < 0 ? "" : value.slice(i + 1);
      return i >= 0 && githubSegment(owner) && githubSegment(repo)
        ? undefined
        : "want owner/repo";
    }
    case "git":
      return hasAnyPrefix(value, "https://", "http://", "ssh://") ||
        scpLike(value)
        ? undefined
        : "want https://, http://, ssh:// or git@host:path";
    case "url":
      return hasAnyPrefix(value, "https://", "http://")
        ? undefined
        : "want http(s) URL";
    case "local":
      return value.startsWith("/") ? undefined : "want absolute path";
  }
}

export const marketplaceSourceSchema = z
  .object({
    type: z.enum(SOURCE_TYPES),
    value: z.string().min(1, "Required"),
    ref: z.string().optional(),
  })
  .superRefine((src, ctx) => {
    if (src.value !== "") {
      const message = sourceError(src.type, src.value);
      if (message) ctx.addIssue({ code: "custom", path: ["value"], message });
    }
    if (src.ref?.startsWith("-")) {
      ctx.addIssue({
        code: "custom",
        path: ["ref"],
        message: "must not start with '-'",
      });
    }
  });

type SourceForm = z.input<typeof marketplaceSourceSchema>;
type Source = components["schemas"]["MarketplaceSource"];

function AddConfirm({
  tool,
  source,
  onBack,
  onDone,
}: {
  tool: Tool;
  source: Source;
  onBack: () => void;
  onDone: () => void;
}) {
  const mutation = useOpMutation<void>({
    toolId: tool.id,
    kind: "marketplaces",
    toolName: tool.name,
    mutationFn: async () =>
      unwrap(
        await api.POST("/tools/{tool}/marketplaces", {
          params: { path: { tool: tool.id } },
          body: { source },
        }),
      ),
  });
  return (
    <ConfirmActionDialog
      open
      onOpenChange={(open) => {
        if (open) return;
        // Success closes the whole flow; cancel returns to the form.
        if (mutation.isSuccess) onDone();
        else onBack();
      }}
      title="Add marketplace"
      description={`Add ${source.value} to ${tool.name}.`}
      confirmLabel="Add"
      mutation={mutation}
      {...targetFor(tool, "marketplaces", "add", { source: source.value })}
    />
  );
}

export function AddMarketplaceDialog({
  tool,
  open,
  onOpenChange,
}: {
  tool: Tool;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}) {
  const [source, setSource] = useState<Source | null>(null);
  const form = useForm<SourceForm>({
    resolver: zodResolver(marketplaceSourceSchema),
    defaultValues: { type: "github", value: "", ref: "" },
  });

  const close = () => {
    setSource(null);
    form.reset();
    onOpenChange(false);
  };

  return (
    <>
      <Dialog
        open={open && !source}
        onOpenChange={(o) => {
          if (!o) close();
        }}
      >
        <DialogContent>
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
                    <Select value={field.value} onValueChange={field.onChange}>
                      <SelectTrigger id="mkt-type" className="w-full">
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        {SOURCE_TYPES.map((t) => (
                          <SelectItem key={t} value={t}>
                            {t}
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
                      aria-invalid={fieldState.invalid}
                      autoComplete="off"
                    />
                    {fieldState.invalid ? (
                      <FieldError errors={[fieldState.error]} />
                    ) : null}
                  </Field>
                )}
              />
              <Controller
                name="ref"
                control={form.control}
                render={({ field, fieldState }) => (
                  <Field data-invalid={fieldState.invalid}>
                    <FieldLabel htmlFor="mkt-ref">Ref (optional)</FieldLabel>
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
            </FieldGroup>
            <DialogFooter>
              <Button type="button" variant="outline" onClick={close}>
                Cancel
              </Button>
              <Button type="submit">Continue</Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>
      {open && source ? (
        <AddConfirm
          tool={tool}
          source={source}
          onBack={() => setSource(null)}
          onDone={close}
        />
      ) : null}
    </>
  );
}
