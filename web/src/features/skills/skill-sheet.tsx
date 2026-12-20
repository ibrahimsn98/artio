import { useQuery } from "@tanstack/react-query";
import Markdown from "react-markdown";
import remarkGfm from "remark-gfm";
import { skillQuery } from "@/api/queries";
import { ErrorState } from "@/components/error-state";
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from "@/components/ui/sheet";
import { Skeleton } from "@/components/ui/skeleton";
import { Table, TableBody, TableCell, TableRow } from "@/components/ui/table";
import { useReturnFocus } from "@/lib/use-return-focus";
import { OriginBadge } from "./columns";

function show(value: unknown): string {
  return typeof value === "string" ? value : JSON.stringify(value);
}

// Skill bodies are third-party content. Raw HTML stays off (no rehype-raw),
// react-markdown's default urlTransform blocks javascript: URLs, and links
// open in a new tab without a referrer or opener.
function SkillBody({ body }: { body: string }) {
  return (
    <div className="space-y-3 text-sm [&_h1]:text-lg [&_h1]:font-semibold [&_h2]:font-semibold [&_pre]:overflow-auto [&_pre]:rounded [&_pre]:bg-muted [&_pre]:p-2 [&_a]:underline [&_ul]:list-disc [&_ul]:pl-5 [&_ol]:list-decimal [&_ol]:pl-5">
      <Markdown
        remarkPlugins={[remarkGfm]}
        components={{
          a: ({ node: _node, ...props }) => (
            <a {...props} target="_blank" rel="noopener noreferrer" />
          ),
          table: ({ node: _node, ...props }) => (
            <table className="w-full border-collapse text-left" {...props} />
          ),
          th: ({ node: _node, ...props }) => (
            <th className="border-b p-1 font-medium" {...props} />
          ),
          td: ({ node: _node, ...props }) => (
            <td className="border-b p-1" {...props} />
          ),
        }}
      >
        {body}
      </Markdown>
    </div>
  );
}

export function SkillSheet({
  toolId,
  name,
  onClose,
}: {
  toolId: string;
  name: string;
  onClose: () => void;
}) {
  const returnFocus = useReturnFocus();
  const query = useQuery(skillQuery(toolId, name));
  const skill = query.data;
  const entries = Object.entries(skill?.frontmatter ?? {});
  return (
    <Sheet
      open
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
    >
      <SheetContent
        onCloseAutoFocus={returnFocus}
        className="overflow-auto p-4 sm:max-w-xl"
      >
        <SheetHeader className="p-0">
          <SheetTitle>{name}</SheetTitle>
          <SheetDescription>
            {skill ? (
              <span className="flex items-center gap-2">
                <OriginBadge origin={skill.origin} />
                <span className="break-all">{skill.path}</span>
              </span>
            ) : (
              "Skill details"
            )}
          </SheetDescription>
        </SheetHeader>
        {query.isPending ? (
          <Skeleton className="h-32 w-full" />
        ) : query.isError ? (
          <ErrorState
            error={query.error}
            onRetry={() => void query.refetch()}
          />
        ) : (
          <>
            {entries.length > 0 ? (
              <Table aria-label="Frontmatter">
                <TableBody>
                  {entries.map(([key, value]) => (
                    <TableRow key={key}>
                      <TableCell className="font-medium">{key}</TableCell>
                      <TableCell className="whitespace-normal break-words">
                        {show(value)}
                      </TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            ) : null}
            <SkillBody body={query.data.body} />
          </>
        )}
      </SheetContent>
    </Sheet>
  );
}
