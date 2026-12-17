import { EyeIcon, EyeOffIcon, PlusIcon, Trash2Icon } from "lucide-react";
import { useState } from "react";
import {
  type Control,
  Controller,
  type UseFormRegister,
  useFieldArray,
  useFormState,
} from "react-hook-form";
import { Button } from "@/components/ui/button";
import { Field, FieldError } from "@/components/ui/field";
import { Input } from "@/components/ui/input";
import { MASK, type McpFormInput, type McpFormValues } from "./mcp-schema";

type Group = "env" | "headers";

// A secret value. The eye toggle only reveals what is typed locally: a masked
// value stays the mask, because the real one never reaches the browser here.
function ValueInput({
  label,
  index,
  register,
  name,
  error,
}: {
  label: string;
  index: number;
  error?: string;
  register: UseFormRegister<McpFormInput>;
  name: `${Group}.${number}.value`;
}) {
  const [shown, setShown] = useState(false);
  const n = index + 1;
  return (
    <div className="relative flex-1">
      <Input
        {...register(name)}
        type={shown ? "text" : "password"}
        aria-label={`${label} value ${n}`}
        autoComplete="off"
        className="pr-9"
        aria-invalid={error !== undefined}
        // Typing into a masked value must replace it, not append to it.
        onFocus={(e) => {
          if (e.currentTarget.value === MASK) e.currentTarget.select();
        }}
      />
      {error ? <FieldError errors={[{ message: error }]} /> : null}
      <Button
        type="button"
        variant="ghost"
        size="icon"
        className="absolute inset-y-0 right-0"
        aria-label={`${shown ? "Hide" : "Show"} ${label} value ${n}`}
        onClick={() => setShown((s) => !s)}
      >
        {shown ? <EyeOffIcon /> : <EyeIcon />}
      </Button>
    </div>
  );
}

export function KvEditor({
  control,
  register,
  name,
  label,
  addLabel,
}: {
  control: Control<McpFormInput, unknown, McpFormValues>;
  register: UseFormRegister<McpFormInput>;
  name: Group;
  label: string;
  addLabel: string;
}) {
  const { fields, append, remove } = useFieldArray({ control, name });
  const { errors } = useFormState({ control, name });
  const rowErrors = errors[name] as
    | ({ value?: { message?: string } } | undefined)[]
    | undefined;
  return (
    <div className="space-y-2">
      {fields.map((f, i) => (
        <div key={f.id} className="flex items-start gap-2">
          <Controller
            name={`${name}.${i}.key`}
            control={control}
            render={({ field, fieldState }) => (
              <Field data-invalid={fieldState.invalid} className="flex-1">
                <Input
                  {...field}
                  aria-label={`${label} key ${i + 1}`}
                  aria-invalid={fieldState.invalid}
                  autoComplete="off"
                />
                {fieldState.invalid ? (
                  <FieldError errors={[fieldState.error]} />
                ) : null}
              </Field>
            )}
          />
          <ValueInput
            label={label}
            index={i}
            register={register}
            name={`${name}.${i}.value`}
            error={rowErrors?.[i]?.value?.message}
          />
          <Button
            type="button"
            variant="ghost"
            size="icon"
            aria-label={`Remove ${label} ${i + 1}`}
            onClick={() => remove(i)}
          >
            <Trash2Icon />
          </Button>
        </div>
      ))}
      <Button
        type="button"
        variant="outline"
        size="sm"
        onClick={() => append({ key: "", value: "" })}
      >
        <PlusIcon />
        {addLabel}
      </Button>
    </div>
  );
}
