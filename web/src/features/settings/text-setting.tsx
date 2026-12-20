import type { ComponentProps } from "react";
import { type Control, Controller } from "react-hook-form";
import {
  Field,
  FieldDescription,
  FieldError,
  FieldLabel,
} from "@/components/ui/field";
import { Input } from "@/components/ui/input";
import type { FormValues } from "./settings-schema";

type TextName =
  | Exclude<keyof FormValues, "tools">
  | `tools.${string}.${"configDir" | "binary"}`;

// One setting that is typed in: its label, input, explanation and error.
export function TextSetting({
  control,
  name,
  label,
  description,
  ...input
}: {
  control: Control<FormValues>;
  name: TextName;
  label: string;
  description: string;
} & Pick<ComponentProps<"input">, "placeholder" | "inputMode">) {
  const id = `setting-${name}`;
  return (
    <Controller
      name={name}
      control={control}
      render={({ field, fieldState }) => (
        <Field data-invalid={fieldState.invalid}>
          <FieldLabel htmlFor={id}>{label}</FieldLabel>
          <Input
            {...field}
            {...input}
            id={id}
            aria-invalid={fieldState.invalid}
            autoComplete="off"
          />
          <FieldDescription>{description}</FieldDescription>
          {fieldState.invalid ? (
            <FieldError errors={[fieldState.error]} />
          ) : null}
        </Field>
      )}
    />
  );
}
