import type { FillStats } from "../../lib/jobtypes";

export type UploadStage = "uploading" | "reading" | "skills" | "inbox" | "done";
export const STAGES: { id: UploadStage; label: string }[] = [
  { id: "uploading", label: "Uploading your CV" },
  { id: "reading", label: "Reading your CV" },
  { id: "skills", label: "Finding your skills" },
  { id: "inbox", label: "Filling your inbox" },
];

/** JR-57: the CV upload's real stages, in the order the request goes through them. Errors say what happened, with Retry. */
export function UploadProgress({ stage, skills, bullets, fill, error, onRetry }: {
  stage: UploadStage; skills?: number; bullets?: number; fill?: FillStats | null; error?: string | null; onRetry?(): void;
}) {
  const at = STAGES.findIndex((s) => s.id === stage);
  const note = (id: UploadStage): string | null => {
    if (id === "skills" && skills !== undefined) return `${skills} skills, ${bullets ?? 0} bullets`;
    if (id === "inbox" && fill) return `${fill.open} open · ${fill.passed_rules} passed rules · ${fill.above_bar} above bar · ${fill.picked} picked`;
    return null;
  };
  return (
    <div className="flex flex-col gap-2" data-testid="upload-progress">
      <ol className="m-0 flex list-none flex-col gap-1 border bg-panel p-3" style={{ borderColor: "var(--line-soft)" }} aria-label="Upload progress">
        {STAGES.map((s, i) => {
          const done = stage === "done" || i < at;
          const now = !error && stage !== "done" && i === at;
          return (
            <li key={s.id} className="flex items-baseline gap-2" aria-current={now ? "step" : undefined}>
              <span aria-hidden="true" className={`t-data ${done ? "text-match-text" : now ? "text-ink-strong" : "text-soft"}`}>{done ? "✓" : now ? (error ? "✕" : "…") : "·"}</span>
              <span className={`t-body ${now || done ? "" : "text-soft"}`}>{s.label}</span>
              {(done || now) && note(s.id) && <span className="t-data text-soft">{note(s.id)}</span>}
            </li>
          );
        })}
      </ol>
      {error && (
        <div className="flex items-center gap-3" role="alert">
          <span className="t-meta text-fault">{error}</span>
          {onRetry && <button type="button" className="btn t-tab" onClick={onRetry}>Retry</button>}
        </div>
      )}
    </div>
  );
}
