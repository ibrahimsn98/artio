import { zodResolver } from "@hookform/resolvers/zod";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useRef, useState } from "react";
import { type FieldErrors, useForm } from "react-hook-form";
import { toast } from "sonner";
import { api, unwrap } from "@/api/client";
import { settingsQuery, toolsQuery } from "@/api/queries";
import type { components } from "@/api/schema";
import { ErrorState, errorMessage } from "@/components/error-state";
import { PageHeader } from "@/components/page-header";
import { Accordion } from "@/components/ui/accordion";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { FieldGroup } from "@/components/ui/field";
import { Skeleton } from "@/components/ui/skeleton";
import { TOOL_IDS } from "@/lib/tool-names";
import {
  type FormValues,
  settingsFormSchema,
  toForm,
  toSettings,
} from "./settings-schema";
import { TextSetting } from "./text-setting";
import { ToolSection } from "./tool-section";

type Settings = components["schemas"]["Settings"];
type Tool = components["schemas"]["Tool"];

function SettingsForm({
  settings,
  tools,
  openTool,
}: {
  settings: Settings;
  tools: Tool[];
  openTool?: Tool["id"];
}) {
  const qc = useQueryClient();
  const [portChanged, setPortChanged] = useState(false);
  const [open, setOpen] = useState<string[]>(openTool ? [openTool] : []);
  const formRef = useRef<HTMLFormElement>(null);
  const form = useForm<FormValues>({
    resolver: zodResolver(settingsFormSchema),
    defaultValues: toForm(settings),
  });
  const { control } = form;

  // Back to values with nothing to save. That takes the buttons away, so a
  // keyboard user who pressed one is put at the form, not at the page's start.
  const settle = (s: Settings) => {
    const at = document.activeElement;
    if (at === document.body || at instanceof HTMLButtonElement) {
      formRef.current?.focus({ preventScroll: true });
    }
    form.reset(toForm(s));
  };

  const save = useMutation<Settings, Error, Settings>({
    mutationFn: async (body) => unwrap(await api.PUT("/settings", { body })),
    onSuccess: async (saved, body) => {
      // Settings apply at once except the port, which only a restart picks up.
      if (body.port !== settings.port) setPortChanged(true);
      qc.setQueryData(settingsQuery().queryKey, saved);
      settle(saved);
      toast.success("Settings saved.");
      await Promise.all([
        qc.invalidateQueries({ queryKey: toolsQuery().queryKey }),
        qc.invalidateQueries({ queryKey: ["tool"] }),
        qc.invalidateQueries({ queryKey: ["updates"] }),
      ]);
    },
  });

  // The form then moves the focus to the first mistake, which has to be on the
  // page for that.
  const openMistakes = (errors: FieldErrors<FormValues>) =>
    setOpen((now) => [
      ...new Set([...now, ...Object.keys(errors.tools ?? {})]),
    ]);

  return (
    <form
      ref={formRef}
      aria-label="Settings"
      tabIndex={-1}
      noValidate
      onSubmit={form.handleSubmit(
        (v) => save.mutate(toSettings(v, settings)),
        openMistakes,
      )}
      // The margin keeps a field that gets the focus, and the error under it,
      // clear of the bar below.
      className="max-w-3xl space-y-6 outline-none [&_input]:scroll-mb-56"
    >
      {portChanged ? (
        <div role="status" className="rounded-md border bg-muted p-3 text-sm">
          Restart artio serve to use the new port.
        </div>
      ) : null}
      <section className="space-y-3">
        <h3 className="font-semibold">General</h3>
        <Card className="px-4 sm:px-6">
          <FieldGroup>
            <TextSetting
              control={control}
              name="port"
              label="Port"
              inputMode="numeric"
              description="The first port artio serve tries. A change applies the next time you start it."
            />
            <TextSetting
              control={control}
              name="updateStaleAfter"
              label="Check for updates again after"
              description="How old the last check may be before artio checks again when you open it, for example 6h."
            />
            <TextSetting
              control={control}
              name="commandTimeout"
              label="Stop a command after"
              description="How long a tool's command may run, for example 2m."
            />
          </FieldGroup>
        </Card>
      </section>
      <section className="space-y-3">
        <h3 className="font-semibold">Tools</h3>
        <Card className="py-0">
          <Accordion
            type="multiple"
            value={open}
            onValueChange={setOpen}
            // At its full height at once: the focus may go into a section as it
            // opens, and the page has to scroll to it.
            className="**:data-[slot=accordion-content]:animate-none"
          >
            {TOOL_IDS.map((id) => (
              <ToolSection
                key={id}
                id={id}
                tool={tools.find((t) => t.id === id)}
                control={control}
              />
            ))}
          </Accordion>
        </Card>
      </section>
      {form.formState.isDirty ? (
        <div className="sticky bottom-4 space-y-3 rounded-xl border bg-popover p-4 shadow-lg">
          {save.isError ? (
            <p role="alert" className="text-sm text-destructive">
              {errorMessage(save.error)}
            </p>
          ) : null}
          <div className="flex flex-wrap items-center justify-end gap-2">
            <p className="mr-auto text-sm">Unsaved changes</p>
            <Button
              type="button"
              variant="outline"
              disabled={save.isPending}
              onClick={() => {
                save.reset();
                settle(settings);
              }}
            >
              Discard
            </Button>
            <Button type="submit" disabled={save.isPending}>
              {save.isPending ? "Saving..." : "Save"}
            </Button>
          </div>
        </div>
      ) : null}
    </form>
  );
}

// tool is the one whose section starts open, for links from elsewhere.
export function SettingsPage({ tool }: { tool?: Tool["id"] }) {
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
  const path = settings.data?.path;
  return (
    <div className="space-y-6">
      <PageHeader
        title="Settings"
        subtitle={
          path ? (
            <span className="wrap-anywhere">{`Saved in ${path}`}</span>
          ) : null
        }
      />
      {settings.data && tools.data ? (
        <SettingsForm
          settings={settings.data}
          tools={tools.data}
          openTool={tool}
        />
      ) : (
        <Skeleton className="h-64 w-full max-w-3xl" />
      )}
    </div>
  );
}
