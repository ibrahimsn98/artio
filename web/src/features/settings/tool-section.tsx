import { type Control, Controller } from "react-hook-form";
import type { components } from "@/api/schema";
import { ToolTile } from "@/components/tool-tile";
import {
  AccordionContent,
  AccordionItem,
  AccordionTrigger,
} from "@/components/ui/accordion";
import {
  Field,
  FieldContent,
  FieldDescription,
  FieldGroup,
  FieldLabel,
} from "@/components/ui/field";
import { Switch } from "@/components/ui/switch";
import { TOOL_NAMES } from "@/lib/tool-names";
import { cn } from "@/lib/utils";
import type { FormValues } from "./settings-schema";
import { TextSetting } from "./text-setting";

type Tool = components["schemas"]["Tool"];

// A tool that is off has no GET /tools row.
function stateOf(tool: Tool | undefined): string {
  if (!tool) return "Off";
  return tool.detected ? tool.displayDir : "Not found";
}

// One tool's settings, under a line that says how the tool is now.
export function ToolSection({
  id,
  tool,
  control,
}: {
  id: Tool["id"];
  tool: Tool | undefined;
  control: Control<FormValues>;
}) {
  const name = TOOL_NAMES[id];
  const switchId = `setting-${id}-managed`;
  return (
    <AccordionItem value={id}>
      <AccordionTrigger className="min-w-0 items-center gap-3 rounded-xl px-4 hover:no-underline sm:px-6">
        <ToolTile id={id} className={cn(!tool?.detected && "opacity-45")} />
        {name}{" "}
        <span
          title={tool?.detected ? tool.configDir : undefined}
          className="min-w-0 flex-1 truncate text-right font-normal text-muted-foreground"
        >
          {stateOf(tool)}
        </span>
      </AccordionTrigger>
      {/* An error can make it taller while it is open. */}
      <AccordionContent className="h-auto px-4 pt-2 pb-6 sm:px-6">
        <FieldGroup>
          <Controller
            name={`tools.${id}.disabled`}
            control={control}
            render={({ field }) => (
              <Field orientation="horizontal">
                <FieldContent>
                  <FieldLabel htmlFor={switchId}>
                    Manage {name} with artio
                  </FieldLabel>
                  <FieldDescription>
                    {`When this is off, artio leaves ${name} alone and does not show it.`}
                  </FieldDescription>
                </FieldContent>
                {/* The setting is the other way around. */}
                <Switch
                  id={switchId}
                  ref={field.ref}
                  checked={!field.value}
                  onCheckedChange={(on) => field.onChange(!on)}
                  onBlur={field.onBlur}
                />
              </Field>
            )}
          />
          <TextSetting
            control={control}
            name={`tools.${id}.configDir`}
            label="Config directory"
            placeholder={tool?.configDir}
            description={`Where ${name} keeps its settings. Leave it empty for the usual folder.`}
          />
          <TextSetting
            control={control}
            name={`tools.${id}.binary`}
            label="Program path"
            placeholder={tool?.binary}
            description={`artio runs this program for every ${name} action. Leave it empty to use the installed one.`}
          />
        </FieldGroup>
      </AccordionContent>
    </AccordionItem>
  );
}
