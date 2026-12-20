import { useQueryClient } from "@tanstack/react-query";
import { CheckIcon, CircleAlertIcon, Loader2Icon } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { checkUpdates } from "@/api/check-updates";
import type { components } from "@/api/schema";
import { errorMessage } from "@/components/error-state";
import { ToolTile } from "@/components/tool-tile";
import {
  AlertDialog,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog";
import { Button } from "@/components/ui/button";
import { Progress } from "@/components/ui/progress";
import { targetFor } from "@/lib/capabilities";
import { count } from "@/lib/plural";
import { TOOL_IDS, TOOL_NAMES } from "@/lib/tool-names";
import { useReturnFocus } from "@/lib/use-return-focus";
import type { UpdateStep } from "./update-queue";
import { runUpdates, type StepResult } from "./update-run";

type ToolId = components["schemas"]["ToolId"];

const list = new Intl.ListFormat("en-GB");

// The tools that the steps change, each once. A shared skill changes several.
function toolsOf(steps: UpdateStep[]): ToolId[] {
  const ids = new Set(
    steps.flatMap((s) => [s.tool.id, ...s.sharedWith.map((t) => t.id)]),
  );
  return TOOL_IDS.filter((id) => ids.has(id));
}

// How it went: "2 updated, 1 failed."
function outcome(results: StepResult[]): string {
  const number = (state: StepResult["state"]) =>
    results.filter((r) => r.state === state).length;
  const parts = [
    { n: number("done"), word: "updated" },
    { n: number("failed"), word: "failed" },
    { n: number("skipped"), word: "not run" },
  ];
  return `${parts
    .filter((p) => p.n > 0)
    .map((p) => `${p.n} ${p.word}`)
    .join(", ")}.`;
}

function StepState({ state }: { state: StepResult["state"] }) {
  switch (state) {
    case "waiting":
      return null;
    case "running":
      return (
        <Loader2Icon
          aria-label="Running"
          className="size-4 text-link motion-safe:animate-spin"
        />
      );
    case "done":
      return <CheckIcon aria-label="Done" className="size-4 text-success" />;
    case "failed":
      return (
        <span className="flex items-center gap-1 text-destructive">
          <CircleAlertIcon aria-hidden="true" className="size-4" />
          <span>Failed</span>
        </span>
      );
    case "skipped":
      return <span className="text-muted-foreground">Not run</span>;
  }
}

// "Claude Code · skill, also for Codex and OMP"
function about({ tool, item, sharedWith, refreshes }: UpdateStep): string {
  const text = `${tool.name} · ${item.kind}`;
  if (refreshes) return `${text}, also updates ${refreshes}`;
  if (sharedWith.length === 0) return text;
  return `${text}, also for ${list.format(sharedWith.map((t) => t.name))}`;
}

function StepRow({ step, result }: { step: UpdateStep; result: StepResult }) {
  const { tool, tab, item } = step;
  const { command, file } = targetFor(tool, tab, "update", item.ref);
  const row = useRef<HTMLLIElement>(null);
  const running = result.state === "running";
  useEffect(() => {
    if (running) row.current?.scrollIntoView({ block: "nearest" });
  }, [running]);
  return (
    <li ref={row} data-state={result.state} className="flex gap-3 p-3 text-sm">
      <ToolTile id={tool.id} />
      <div className="min-w-0 flex-1 space-y-1">
        <div className="flex items-start justify-between gap-3">
          <p className="font-medium wrap-anywhere">{item.ref}</p>
          <div className="shrink-0">
            <StepState state={result.state} />
          </div>
        </div>
        <p className="text-muted-foreground">{about(step)}</p>
        <code className="block font-mono text-xs wrap-anywhere text-muted-foreground">
          {command ?? (file ? `Edits ${file}` : "")}
        </code>
        {result.error ? (
          <p className="whitespace-pre-line wrap-anywhere text-destructive">
            {result.error}
          </p>
        ) : null}
      </div>
    </li>
  );
}

type Phase = "confirm" | "running" | "checking" | "finished";

// Shows what will run, asks once, then runs it step by step and says how each
// one went. It can be closed before and after, but not while updates run.
export function UpdateAllDialog({
  steps,
  onClose,
}: {
  steps: UpdateStep[];
  onClose: () => void;
}) {
  const qc = useQueryClient();
  const [phase, setPhase] = useState<Phase>("confirm");
  const [results, setResults] = useState<StepResult[]>(() =>
    steps.map(() => ({ state: "waiting" })),
  );
  const [stopping, setStopping] = useState(false);
  const [checkError, setCheckError] = useState("");
  // State updates late: the refs make a second click in the same tick a no-op
  // and let the run see the wish to stop.
  const started = useRef(false);
  const returnFocus = useReturnFocus();
  const stop = useRef(false);

  const running = phase === "running";
  useEffect(() => {
    if (!running) return;
    const ask = (e: BeforeUnloadEvent) => e.preventDefault();
    window.addEventListener("beforeunload", ask);
    return () => window.removeEventListener("beforeunload", ask);
  }, [running]);

  const run = async () => {
    if (started.current) return;
    started.current = true;
    setPhase("running");
    const final = await runUpdates(steps, {
      onResult: (index, result) =>
        setResults((all) => all.map((r, i) => (i === index ? result : r))),
      stopped: () => stop.current,
    });
    setResults(final);
    setPhase("checking");
    // A failed update can have changed something too.
    const touched = toolsOf(
      steps.filter((_, i) => final[i]?.state !== "skipped"),
    );
    for (const id of touched) {
      void qc.invalidateQueries({ queryKey: ["tool", id] });
      void qc.invalidateQueries({ queryKey: ["skill", id] });
    }
    try {
      await checkUpdates(qc, touched);
    } catch (error) {
      setCheckError(errorMessage(error));
      void qc.invalidateQueries({ queryKey: ["updates"] });
    }
    setPhase("finished");
  };

  const settled = results.filter(
    (r) => r.state === "done" || r.state === "failed",
  ).length;
  const current = steps[results.findIndex((r) => r.state === "running")];
  const restart = toolsOf(steps.filter((_, i) => results[i]?.restart)).map(
    (id) => TOOL_NAMES[id],
  );
  const over = phase === "checking" || phase === "finished";

  // In a long list, a failure can be far from the last one that ran.
  const rows = useRef<HTMLUListElement>(null);
  const closeButton = useRef<HTMLButtonElement>(null);
  useEffect(() => {
    if (!over) return;
    const failed = rows.current?.querySelector("[data-state=failed]");
    failed?.scrollIntoView({ block: "nearest" });
    // The button that had the focus is gone.
    closeButton.current?.focus();
  }, [over]);

  return (
    <AlertDialog
      open
      onOpenChange={(open) => {
        if (!open && !running) onClose();
      }}
    >
      <AlertDialogContent
        onCloseAutoFocus={returnFocus}
        className="max-h-[calc(100svh-2rem)] grid-rows-[auto_minmax(0,1fr)_auto] data-[size=default]:max-w-[calc(100vw-2rem)] data-[size=default]:sm:max-w-xl"
      >
        <AlertDialogHeader>
          <AlertDialogTitle>
            {over ? "Updates finished" : running ? "Updating" : "Update all"}
          </AlertDialogTitle>
          <AlertDialogDescription role="status">
            {over
              ? outcome(results)
              : running
                ? `Updating ${Math.min(settled + 1, steps.length)} of ${steps.length}${current ? `: ${current.item.ref}` : ""}`
                : "These run one after another. If one fails, the others still run."}
          </AlertDialogDescription>
          {running ? (
            <Progress
              aria-label="Updates"
              value={Math.round((settled / steps.length) * 100)}
            />
          ) : null}
          {over && restart.length > 0 ? (
            <p className="text-sm font-medium">
              {`Restart ${list.format(restart)} to apply.`}
            </p>
          ) : null}
          {phase === "checking" ? (
            <p className="text-sm text-muted-foreground">
              Checking for updates again…
            </p>
          ) : null}
          {checkError ? (
            <p className="text-sm text-destructive">
              {`Couldn't check for updates again: ${checkError}`}
            </p>
          ) : null}
        </AlertDialogHeader>
        <ul ref={rows} className="divide-y overflow-y-auto rounded-lg border">
          {steps.map((step, i) => (
            <StepRow
              key={`${step.tool.id} ${step.item.kind} ${step.item.ref}`}
              step={step}
              result={results[i] ?? { state: "waiting" }}
            />
          ))}
        </ul>
        <AlertDialogFooter>
          {over ? (
            <Button ref={closeButton} onClick={onClose}>
              Close
            </Button>
          ) : running ? (
            <Button
              variant="outline"
              disabled={stopping}
              onClick={() => {
                stop.current = true;
                setStopping(true);
              }}
            >
              {stopping ? "Stopping…" : "Stop after this one"}
            </Button>
          ) : (
            <>
              <AlertDialogCancel>Cancel</AlertDialogCancel>
              <Button onClick={() => void run()}>
                {`Update ${count(steps.length, "item")}`}
              </Button>
            </>
          )}
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
}
