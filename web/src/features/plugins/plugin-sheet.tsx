import { useQuery } from "@tanstack/react-query";
import { resourceQuery } from "@/api/queries";
import type { components } from "@/api/schema";
import { LongText } from "@/components/data-table";
import { Detail, DetailList, DetailSheet } from "@/components/detail-sheet";
import { RelativeTime } from "@/components/relative-time";
import { Revision } from "@/components/revision";
import { Button } from "@/components/ui/button";
import { supports } from "@/lib/capabilities";
import { type Plugin, type UpdateStatus, VersionBadge } from "./columns";

type Tool = components["schemas"]["Tool"];
type CatalogEntry = components["schemas"]["CatalogEntry"];

function Skills({ tool, plugin }: { tool: Tool; plugin: Plugin }) {
  const skills = useQuery({
    ...resourceQuery(tool.id, "skills"),
    enabled: supports(tool, "skills", "list"),
  });
  const own = (skills.data ?? []).filter((s) => s.pluginId === plugin.id);
  if (own.length === 0) return null;
  return (
    <section className="space-y-3 border-t pt-6">
      <h3 className="font-semibold">Skills</h3>
      <ul className="space-y-3">
        {own.map((s) => (
          <li key={s.name}>
            <p className="font-medium wrap-anywhere">{s.name}</p>
            <p className="wrap-anywhere text-muted-foreground">
              <LongText>{s.description}</LongText>
            </p>
          </li>
        ))}
      </ul>
    </section>
  );
}

// Everything artio knows about one plugin. entry is what the tool's catalog
// says about it, if there is one. An action that is left out cannot be done.
export function PluginSheet({
  tool,
  plugin,
  entry,
  update,
  onUpdate,
  onToggle,
  onRemove,
  onClose,
}: {
  tool: Tool;
  plugin: Plugin;
  entry?: CatalogEntry;
  // The update the last check found.
  update?: UpdateStatus;
  onUpdate?: () => void;
  onToggle?: () => void;
  onRemove?: () => void;
  onClose: () => void;
}) {
  const { installedAt, updatedAt } = plugin;
  return (
    <DetailSheet
      title={plugin.name}
      badges={update ? <VersionBadge update={update} /> : null}
      description={entry?.description || `A plugin in ${tool.name}.`}
      actions={
        onUpdate || onToggle || onRemove ? (
          <>
            {onUpdate ? (
              <Button
                variant={update ? "default" : "outline"}
                onClick={onUpdate}
              >
                Update
              </Button>
            ) : null}
            {onToggle ? (
              <Button variant="outline" onClick={onToggle}>
                {plugin.enabled ? "Disable" : "Enable"}
              </Button>
            ) : null}
            {onRemove ? (
              <Button
                variant="destructive"
                className="ml-auto"
                onClick={onRemove}
              >
                Uninstall
              </Button>
            ) : null}
          </>
        ) : null
      }
      onClose={onClose}
    >
      <DetailList>
        <Detail label="Version">
          {plugin.version ? <Revision value={plugin.version} /> : null}
        </Detail>
        <Detail label="Category">{entry?.category}</Detail>
        <Detail label="Marketplace">{plugin.marketplace}</Detail>
        <Detail label="Source">{plugin.source}</Detail>
        <Detail label="Commit">
          {plugin.commitSha ? <Revision value={plugin.commitSha} /> : null}
        </Detail>
        <Detail label="Installed">
          {installedAt ? <RelativeTime value={installedAt} /> : null}
        </Detail>
        <Detail label="Updated">
          {updatedAt ? <RelativeTime value={updatedAt} /> : null}
        </Detail>
      </DetailList>
      <Skills tool={tool} plugin={plugin} />
    </DetailSheet>
  );
}
