import { useQuery } from "@tanstack/react-query";
import Markdown from "react-markdown";
import remarkGfm from "remark-gfm";
import { skillQuery } from "@/api/queries";
import { Detail, DetailList, DetailSheet } from "@/components/detail-sheet";
import { ErrorState } from "@/components/error-state";
import { Revision } from "@/components/revision";
import { Skeleton } from "@/components/ui/skeleton";
import { cn } from "@/lib/utils";
import { OriginBadge, type Skill } from "./columns";
import { LastUsed } from "./last-used";

function show(value: unknown): string {
  return typeof value === "string" ? value : JSON.stringify(value);
}

const MARKDOWN = cn(
  "space-y-4 leading-relaxed wrap-anywhere",
  "[&_h1]:text-xl [&_h1]:font-semibold [&_h1]:tracking-tight",
  "[&_h2]:pt-2 [&_h2]:text-base [&_h2]:font-semibold [&_h3]:font-semibold",
  "[&_ul]:list-disc [&_ul]:space-y-1 [&_ul]:pl-5 [&_ol]:list-decimal [&_ol]:space-y-1 [&_ol]:pl-5 [&_li]:marker:text-muted-foreground",
  "[&_a]:text-link [&_a]:underline [&_a]:underline-offset-4",
  "[&_code]:rounded [&_code]:bg-muted [&_code]:px-1 [&_code]:py-0.5 [&_code]:font-mono [&_code]:text-[0.85em]",
  "[&_pre]:overflow-x-auto [&_pre]:rounded-lg [&_pre]:bg-muted [&_pre]:p-3 [&_pre_code]:bg-transparent [&_pre_code]:p-0",
  "[&_blockquote]:border-l-2 [&_blockquote]:pl-4 [&_blockquote]:text-muted-foreground",
);

// Skill bodies are third-party content. Raw HTML stays off (no rehype-raw),
// react-markdown's default urlTransform blocks javascript: URLs, and links
// open in a new tab without a referrer or opener.
function SkillBody({ body }: { body: string }) {
  return (
    <div className={MARKDOWN}>
      <Markdown
        remarkPlugins={[remarkGfm]}
        components={{
          a: ({ node: _node, ...props }) => (
            <a {...props} target="_blank" rel="noopener noreferrer" />
          ),
          // The page loads no outside images (see the security headers), so
          // its words stand in for one.
          img: ({ alt }) =>
            alt ? (
              <span className="text-muted-foreground">{`[${alt}]`}</span>
            ) : null,
          table: ({ node: _node, ...props }) => (
            <div className="overflow-x-auto">
              <table className="w-full border-collapse text-left" {...props} />
            </div>
          ),
          th: ({ node: _node, ...props }) => (
            <th className="border-b py-1.5 pr-4 font-medium" {...props} />
          ),
          td: ({ node: _node, ...props }) => (
            <td className="border-b py-1.5 pr-4 align-top" {...props} />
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
  skill,
  withLastUsed,
  onClose,
}: {
  toolId: string;
  skill: Skill;
  withLastUsed: boolean;
  onClose: () => void;
}) {
  const query = useQuery(skillQuery(toolId, skill.name));
  const { source } = skill;
  // The sheet's head has these two.
  const {
    name: _name,
    description: _description,
    ...more
  } = query.data?.frontmatter ?? {};
  return (
    <DetailSheet
      title={skill.name}
      badges={<OriginBadge origin={skill.origin} />}
      description={skill.description || "This skill has no description."}
      onClose={onClose}
    >
      <DetailList>
        <Detail label="Last used">
          {withLastUsed ? <LastUsed usage={skill.usage} withCount /> : null}
        </Detail>
        <Detail label="Plugin">{skill.pluginId}</Detail>
        <Detail label="Source">
          {source?.repo ? (
            <>
              {source.repo}
              {source.commit ? (
                <>
                  {" at "}
                  <Revision value={source.commit} />
                </>
              ) : null}
            </>
          ) : null}
        </Detail>
        <Detail label="Folder">{skill.path}</Detail>
        <Detail label="Links to">{skill.target}</Detail>
        {Object.entries(more).map(([key, value]) => (
          <Detail key={key} label={key}>
            {show(value)}
          </Detail>
        ))}
      </DetailList>
      {query.isPending ? (
        <Skeleton className="h-32 w-full" />
      ) : query.isError ? (
        <ErrorState error={query.error} onRetry={() => void query.refetch()} />
      ) : (
        <div className="border-t pt-6">
          <SkillBody body={query.data.body} />
        </div>
      )}
    </DetailSheet>
  );
}
