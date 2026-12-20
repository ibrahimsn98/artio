import { zodResolver } from "@hookform/resolvers/zod";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { Controller, useForm } from "react-hook-form";
import { toast } from "sonner";
import { z } from "zod";
import { api, unwrap } from "@/api/client";
import { settingsQuery, toolsQuery } from "@/api/queries";
import type { components } from "@/api/schema";
import { ErrorState, errorMessage } from "@/components/error-state";
import { PageHeader } from "@/components/page-header";
import { Button } from "@/components/ui/button";
import {
  Field,
  FieldDescription,
  FieldError,
  FieldGroup,
  FieldLabel,
  FieldLegend,
  FieldSet,
} from "@/components/ui/field";
import { Input } from "@/components/ui/input";
import { Skeleton } from "@/components/ui/skeleton";
import { Switch } from "@/components/ui/switch";
import { TOOL_IDS, TOOL_NAMES } from "@/lib/tool-names";

type Settings = components["schemas"]["Settings"];
type Tool = components["schemas"]["Tool"];
type Override = components["schemas"]["ToolOverride"];

// Go time.ParseDuration for positive values: one or more number+unit parts
// ("6h", "1h30m", "1.5s"); every part needs a unit. The server rejects zero
// (update staleness and command timeout must be > 0), so the form does too.
const DURATION = /^((\d+(\.\d*)?|\.\d+)(ns|us|µs|μs|ms|s|m|h))+$/;
export const durationSchema = z
  .string()
  .regex(DURATION, "Use a duration like 6h or 1h30m.")
  .refine((v) => /[1-9]/.test(v), "Must be greater than zero.");

const PORT_MESSAGE = "Enter a port from 1 to 65535.";
const portSchema = z
  .string()
  .regex(/^\d+$/, PORT_MESSAGE)
  .refine((v) => Number(v) >= 1 && Number(v) <= 65535, PORT_MESSAGE);

const settingsFormSchema = z.object({
  port: portSchema,
  updateStaleAfter: durationSchema,
  commandTimeout: durationSchema,
  tools: z.record(
    z.string(),
    z.object({
      configDir: z.string(),
      binary: z.string(),
      disabled: z.boolean(),
    }),
  ),
});

type FormValues = z.infer<typeof settingsFormSchema>;

const emptyOverride: Override = { configDir: "", binary: "", disabled: false };

// Every tool gets a section, not only those GET /tools lists: it leaves
// out disabled tools, and PUT /settings replaces the whole file, so a tool
// missing from the form would lose its override and be re-enabled.
function toForm(s: Settings): FormValues {
  return {
    port: String(s.port),
    updateStaleAfter: s.updateStaleAfter,
    commandTimeout: s.commandTimeout,
    tools: Object.fromEntries(
      TOOL_IDS.map((id) => [id, { ...emptyOverride, ...s.tools[id] }]),
    ),
  };
}

// Starts from what the server holds, so nothing the form does not show is
// dropped.
function toSettings(v: FormValues, base: Settings): Settings {
  return {
    port: Number(v.port),
    updateStaleAfter: v.updateStaleAfter,
    commandTimeout: v.commandTimeout,
    tools: { ...base.tools, ...v.tools },
  };
}

function SettingsForm({
  settings,
  tools,
}: {
  settings: Settings;
  tools: Tool[];
}) {
  const qc = useQueryClient();
  const [portChanged, setPortChanged] = useState(false);
  const form = useForm<FormValues>({
    resolver: zodResolver(settingsFormSchema),
    defaultValues: toForm(settings),
  });

  const save = useMutation<Settings, Error, Settings>({
    mutationFn: async (body) => unwrap(await api.PUT("/settings", { body })),
    onSuccess: async (saved, body) => {
      // Settings apply at once except the port, which only a restart picks up.
      if (body.port !== settings.port) setPortChanged(true);
      qc.setQueryData(settingsQuery().queryKey, saved);
      form.reset(toForm(saved));
      toast.success("Settings saved.");
      await Promise.all([
        qc.invalidateQueries({ queryKey: toolsQuery().queryKey }),
        qc.invalidateQueries({ queryKey: ["tool"] }),
        qc.invalidateQueries({ queryKey: ["updates"] }),
      ]);
    },
  });

  return (
    <form
      noValidate
      onSubmit={form.handleSubmit((v) => save.mutate(toSettings(v, settings)))}
      className="max-w-2xl space-y-6"
    >
      {portChanged ? (
        <div role="status" className="rounded-md border bg-muted p-3 text-sm">
          Restart artio serve to use the new port.
        </div>
      ) : null}
      <FieldGroup>
        <Field>
          <FieldLabel htmlFor="settings-path">Settings file</FieldLabel>
          <Input id="settings-path" readOnly value={settings.path ?? ""} />
        </Field>
        <Controller
          name="port"
          control={form.control}
          render={({ field, fieldState }) => (
            <Field data-invalid={fieldState.invalid}>
              <FieldLabel htmlFor="settings-port">Port</FieldLabel>
              <Input
                {...field}
                id="settings-port"
                inputMode="numeric"
                aria-invalid={fieldState.invalid}
              />
              <FieldDescription>
                First port artio serve tries. A change applies on the next artio
                serve; the running server keeps its port.
              </FieldDescription>
              {fieldState.invalid ? (
                <FieldError errors={[fieldState.error]} />
              ) : null}
            </Field>
          )}
        />
        <Controller
          name="updateStaleAfter"
          control={form.control}
          render={({ field, fieldState }) => (
            <Field data-invalid={fieldState.invalid}>
              <FieldLabel htmlFor="settings-stale">Update staleness</FieldLabel>
              <Input
                {...field}
                id="settings-stale"
                aria-invalid={fieldState.invalid}
              />
              <FieldDescription>
                How old the last update check may be before artio re-checks on
                open, e.g. 6h.
              </FieldDescription>
              {fieldState.invalid ? (
                <FieldError errors={[fieldState.error]} />
              ) : null}
            </Field>
          )}
        />
        <Controller
          name="commandTimeout"
          control={form.control}
          render={({ field, fieldState }) => (
            <Field data-invalid={fieldState.invalid}>
              <FieldLabel htmlFor="settings-timeout">
                Command timeout
              </FieldLabel>
              <Input
                {...field}
                id="settings-timeout"
                aria-invalid={fieldState.invalid}
              />
              <FieldDescription>
                How long a tool command may run, e.g. 2m.
              </FieldDescription>
              {fieldState.invalid ? (
                <FieldError errors={[fieldState.error]} />
              ) : null}
            </Field>
          )}
        />
      </FieldGroup>
      {TOOL_IDS.map((id) => {
        const name = TOOL_NAMES[id];
        // A disabled tool has no GET /tools row, so no default to show.
        const defaultDir = tools.find((t) => t.id === id)?.configDir;
        return (
          <FieldSet key={id}>
            <FieldLegend>{name}</FieldLegend>
            <FieldGroup>
              <Controller
                name={`tools.${id}.configDir`}
                control={form.control}
                render={({ field }) => (
                  <Field>
                    <FieldLabel htmlFor={`${id}-configDir`}>
                      Config directory
                    </FieldLabel>
                    <Input
                      {...field}
                      id={`${id}-configDir`}
                      placeholder={defaultDir}
                      autoComplete="off"
                    />
                  </Field>
                )}
              />
              <Controller
                name={`tools.${id}.binary`}
                control={form.control}
                render={({ field }) => (
                  <Field>
                    <FieldLabel htmlFor={`${id}-binary`}>
                      Binary override
                    </FieldLabel>
                    <Input {...field} id={`${id}-binary`} autoComplete="off" />
                    <FieldDescription>
                      artio runs this file for every {name} action.
                    </FieldDescription>
                  </Field>
                )}
              />
              <Controller
                name={`tools.${id}.disabled`}
                control={form.control}
                render={({ field }) => (
                  <Field orientation="horizontal">
                    <Switch
                      id={`${id}-disabled`}
                      checked={field.value}
                      onCheckedChange={field.onChange}
                    />
                    <FieldLabel htmlFor={`${id}-disabled`}>
                      Disable {name}
                    </FieldLabel>
                  </Field>
                )}
              />
            </FieldGroup>
          </FieldSet>
        );
      })}
      {save.isError ? (
        <div role="alert" className="rounded-md border p-3 text-sm">
          {errorMessage(save.error)}
        </div>
      ) : null}
      <Button type="submit" disabled={save.isPending}>
        {save.isPending ? "Saving..." : "Save"}
      </Button>
    </form>
  );
}

export function SettingsPage() {
  const settings = useQuery(settingsQuery());
  const tools = useQuery(toolsQuery());
  if (settings.isError)
    return (
      <ErrorState
        error={settings.error}
        onRetry={() => void settings.refetch()}
      />
    );
  if (tools.isError)
    return (
      <ErrorState error={tools.error} onRetry={() => void tools.refetch()} />
    );
  return (
    <div className="space-y-4">
      <PageHeader title="Settings" />
      {settings.data && tools.data ? (
        <SettingsForm settings={settings.data} tools={tools.data} />
      ) : (
        <Skeleton className="h-64 w-full max-w-2xl" />
      )}
    </div>
  );
}
