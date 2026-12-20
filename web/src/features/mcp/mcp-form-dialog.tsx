import { zodResolver } from "@hookform/resolvers/zod";
import { useState } from "react";
import { Controller, useForm, useWatch } from "react-hook-form";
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
import { Textarea } from "@/components/ui/textarea";
import { useReturnFocus } from "@/lib/use-return-focus";
import { KvEditor } from "./kv-editor";
import {
  fromMcpServer,
  type McpFormInput,
  type McpFormValues,
  type McpServer,
  mcpFormSchema,
  TRANSPORTS,
  toMcpServer,
} from "./mcp-schema";

type Tool = components["schemas"]["Tool"];

const EMPTY: McpFormInput = {
  name: "",
  transport: "stdio",
  command: "",
  args: [],
  env: [],
  url: "",
  headers: [],
};

function SaveConfirm({
  tool,
  body,
  editing,
  onBack,
  onDone,
  returnFocus,
}: {
  tool: Tool;
  body: McpServer;
  editing: boolean;
  onBack: () => void;
  onDone: () => void;
  returnFocus: (event: Event) => void;
}) {
  return (
    <OpConfirm
      tool={tool}
      tab="mcp"
      action={editing ? "edit" : "add"}
      arg={body.name}
      request={async () =>
        editing
          ? unwrap(
              await api.PUT("/tools/{tool}/mcp-servers/{name}", {
                params: { path: { tool: tool.id, name: body.name } },
                body,
              }),
            )
          : unwrap(
              await api.POST("/tools/{tool}/mcp-servers", {
                params: { path: { tool: tool.id } },
                body,
              }),
            )
      }
      title={editing ? "Save MCP server" : "Add MCP server"}
      description={
        editing
          ? `Replace ${body.name} in ${tool.name}.`
          : `Add ${body.name} to ${tool.name}.`
      }
      confirmLabel={editing ? "Save" : "Add"}
      onClose={onBack}
      onSuccess={onDone}
      returnFocus={returnFocus}
    />
  );
}

// Add (no `server`) and edit (the listed, masked `server`) share this form.
// Mount it only while it is in use; it starts from fresh values each time.
export function McpFormDialog({
  tool,
  server,
  onClose,
}: {
  tool: Tool;
  server?: McpServer;
  onClose: () => void;
}) {
  const editing = server !== undefined;
  const returnFocus = useReturnFocus();
  const [body, setBody] = useState<McpServer | null>(null);
  const form = useForm<McpFormInput, unknown, McpFormValues>({
    resolver: zodResolver(mcpFormSchema),
    defaultValues: server ? fromMcpServer(server) : EMPTY,
  });
  const transport = useWatch({ control: form.control, name: "transport" });
  const { control, register } = form;

  return (
    <>
      <Dialog
        open={!body}
        onOpenChange={(open) => {
          if (!open) onClose();
        }}
      >
        <DialogContent
          onCloseAutoFocus={returnFocus}
          className="max-h-[90vh] overflow-auto"
        >
          <form
            noValidate
            onSubmit={form.handleSubmit((v) => setBody(toMcpServer(v, server)))}
            className="space-y-4"
          >
            <DialogHeader>
              <DialogTitle>
                {editing ? `Edit ${server.name}` : "Add MCP server"}
              </DialogTitle>
              <DialogDescription>
                {editing
                  ? `Change this server in ${tool.name}. Secrets you leave untouched are kept.`
                  : `Register an MCP server with ${tool.name}.`}
              </DialogDescription>
            </DialogHeader>
            <FieldGroup>
              <Controller
                name="name"
                control={control}
                render={({ field, fieldState }) => (
                  <Field data-invalid={fieldState.invalid}>
                    <FieldLabel htmlFor="mcp-name">Name</FieldLabel>
                    <Input
                      {...field}
                      id="mcp-name"
                      readOnly={editing}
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
                name="transport"
                control={control}
                render={({ field }) => (
                  <Field>
                    <FieldLabel htmlFor="mcp-transport">Transport</FieldLabel>
                    <Select value={field.value} onValueChange={field.onChange}>
                      <SelectTrigger id="mcp-transport" className="w-full">
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        {TRANSPORTS.map((t) => (
                          <SelectItem key={t} value={t}>
                            {t}
                          </SelectItem>
                        ))}
                      </SelectContent>
                    </Select>
                  </Field>
                )}
              />
              {transport === "stdio" ? (
                <>
                  <Controller
                    name="command"
                    control={control}
                    render={({ field, fieldState }) => (
                      <Field data-invalid={fieldState.invalid}>
                        <FieldLabel htmlFor="mcp-command">Command</FieldLabel>
                        <Input
                          {...field}
                          id="mcp-command"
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
                    name="args"
                    control={control}
                    render={({ field }) => (
                      <Field>
                        <FieldLabel htmlFor="mcp-args">
                          Arguments (one per line)
                        </FieldLabel>
                        <Textarea
                          id="mcp-args"
                          ref={field.ref}
                          name={field.name}
                          onBlur={field.onBlur}
                          value={field.value.join("\n")}
                          onChange={(e) =>
                            field.onChange(e.target.value.split("\n"))
                          }
                          className="font-mono text-xs"
                        />
                      </Field>
                    )}
                  />
                  <Field>
                    <FieldLabel>Environment</FieldLabel>
                    <KvEditor
                      control={control}
                      register={register}
                      name="env"
                      label="env"
                      addLabel="Add env variable"
                    />
                  </Field>
                </>
              ) : (
                <>
                  <Controller
                    name="url"
                    control={control}
                    render={({ field, fieldState }) => (
                      <Field data-invalid={fieldState.invalid}>
                        <FieldLabel htmlFor="mcp-url">URL</FieldLabel>
                        <Input
                          {...field}
                          id="mcp-url"
                          aria-invalid={fieldState.invalid}
                          autoComplete="off"
                        />
                        {fieldState.invalid ? (
                          <FieldError errors={[fieldState.error]} />
                        ) : null}
                      </Field>
                    )}
                  />
                  <Field>
                    <FieldLabel>Headers</FieldLabel>
                    <KvEditor
                      control={control}
                      register={register}
                      name="headers"
                      label="header"
                      addLabel="Add header"
                    />
                  </Field>
                </>
              )}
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
      {body ? (
        <SaveConfirm
          tool={tool}
          body={body}
          editing={editing}
          onBack={() => setBody(null)}
          onDone={onClose}
          returnFocus={returnFocus}
        />
      ) : null}
    </>
  );
}
