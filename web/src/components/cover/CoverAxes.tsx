// Cover v3 C2+C3: what the owner steers, named by the job. One PullBar per axis (the job's requirements and research
// that their CV evidences), ranked by headroom; themes the CV lacks are gaps, shown and never steered. The fill is
// where the paragraph each axis rewrites measures now; the thumb is what was asked; the delta is the last steer's
// measured change (within the dead band it reads "no change"). Tone and length sit under Style.
import { useEffect, useState } from "react";
import { PullBar } from "../bits/PullBar";
import { canLeanAway, type CoverAxes as Axes, type Dials } from "../../lib/cover";
import { fromOf } from "../../lib/gapanswers";
import { GapQuestion } from "./GapQuestion";

const STYLE: { key: keyof Dials; label: string; hint: string }[] = [
  { key: "warmth", label: "Tone", hint: "formal to warm" },
  { key: "technical", label: "Detail", hint: "plain to technical" },
  { key: "length", label: "Length", hint: "shorter to longer" },
];

export function CoverAxes({ data, failed, writing, onRetry, requested, deltas, busy, base, onLean, onHover, onBase, onSwap, onEmphasise }: {
  /** F emphasis: the requirement as a theme (from the ad: an angle the letter shows understanding of, never a claim). */
  onEmphasise?: (label: string) => void;
  data: Axes | null;
  /** The axes could not be read (the embedder or the api failed): said, with Retry, and Style open instead. */
  failed?: boolean;
  /** The letter is being written: the bars read live but steer once it rests. */
  writing?: boolean;
  onRetry?: () => void;
  requested: Record<number, number>;
  deltas: Record<number, number | null>;
  busy: number | null;
  base: Dials;
  onLean: (axis: number, pull: number) => void;
  onHover: (axis: number | null) => void;
  onBase?: (d: Dials) => void;
  /** Cover v4 D2: rewrite the axis's paragraph with another of its CV lines (an aim over the paragraph). */
  onSwap?: (axis: number, bulletId: string) => void;
}) {
  const [style, setStyle] = useState(false);
  const [swapFor, setSwapFor] = useState<number | null>(null);
  // Without the job's axes, Style is what steers: open it rather than leave a panel that only says "failed".
  useEffect(() => { if (failed && !data) setStyle(true); }, [failed, data]);
  // QA 15:30 D4: two axes drawing on one bullet read as a bug; each row names the first evidence not named above it.
  const named = new Set<string>();
  const hintOf = (a: Axes["axes"][number]) => {
    const e = a.evidence.find((x) => !named.has(x.bullet_id)) ?? a.evidence[0];
    if (e) named.add(e.bullet_id);
    return e ? `${fromOf(e.bullet_id)}: ${e.text}` : undefined;
  };
  return (
    <section className="sp-axes" aria-label="Steer this letter">
      <div className="sp-axes-head">
        <span className="ov-eyebrow">This job's requirements{writing && data ? <span className="t-meta normal-case"> · reading as it is written; steer once it rests</span> : null}</span>
        {onBase && <button type="button" className="btn ghost t-tab" aria-expanded={style} onClick={() => setStyle((v) => !v)}>Style</button>}
      </div>
      {!data && failed ? (
        <p className="t-meta m-0" role="alert">Couldn't read this job's themes, so there is nothing job-specific to steer yet. Style below still sets tone, detail and length.{" "}
          {onRetry && <button type="button" className="linkbtn t-meta" onClick={onRetry}>Retry</button>}</p>
      ) : !data ? <p className="t-meta m-0" role="status">Reading the job's themes from the letter as it is written…</p> : !data.axes.length && !data.gaps.length
        ? <p className="t-meta m-0">No themes to steer on for this job.</p> : null}
      {/* Cover v4 D2: requirement cards are the control. Each says whether the letter uses the requirement, which CV
          line it draws on, and offers Add (or More), Less and Swap evidence; the bar under it only reads the
          paragraph's measure and the last steer's change. Gaps are named, never steered. */}
      {data?.axes.map((a) => {
        const used = a.para_value > data.dead_band;
        const off = !!writing || (busy !== null && busy !== a.id);
        return (
          <article key={a.id} className="ov sp-req" aria-label={a.label} onPointerEnter={() => onHover(a.id)} onPointerLeave={() => onHover(null)}>
            <div className="ov-head">
              <span className="t-body m-0 font-semibold">{a.label}</span>
              {/* QA final P1 7: plain meanings, no amber or red for a choice the owner has not made yet. */}
              <span className={`pill ${used ? "match" : "below"}`}>{used ? "In your letter" : "In your CV, not used yet"}</span>
            </div>
            {hintOf(a) && <p className="t-meta m-0">{hintOf(a)}</p>}
            <PullBar label={a.label} requested={requested[a.id] ?? 0} measured={a.para_value} delta={deltas[a.id] ?? null}
              deadBand={data.dead_band} busy={busy === a.id} disabled stops={[0]} />
            <div className="flex flex-wrap gap-2">
              <button type="button" className="btn t-tab" disabled={off} onClick={() => onLean(a.id, used ? 0.5 : 1)}>{used ? "More" : "Add"}</button>
              {canLeanAway(a, data.dead_band) && <button type="button" className="btn ghost t-tab" disabled={off} onClick={() => onLean(a.id, -0.5)}>Less</button>}
              {onSwap && a.evidence.length > 1 && (
                <button type="button" className="btn ghost t-tab" disabled={off} aria-expanded={swapFor === a.id} onClick={() => setSwapFor((v) => (v === a.id ? null : a.id))}>Swap evidence</button>
              )}
              {onEmphasise && <button type="button" className="btn ghost t-tab" disabled={off} onClick={() => onEmphasise(a.label)}>Emphasise</button>}
            </div>
            {swapFor === a.id && onSwap && (
              <ul className="m-0 flex list-none flex-col gap-1 p-0" aria-label={`Evidence for ${a.label}`}>
                {a.evidence.map((e) => (
                  <li key={e.bullet_id}><button type="button" className="linkbtn t-meta text-left" disabled={off}
                    onClick={() => { setSwapFor(null); onSwap(a.id, e.bullet_id); }}>{e.text}</button></li>
                ))}
              </ul>
            )}
          </article>
        );
      })}
      {data?.gaps.map((g) => (
        <article key={`gap-${g.id}`} className="ov sp-req" aria-label={g.label}>
          <div className="ov-head"><span className="t-body m-0 font-semibold">{g.label}</span><span className="pill below">Not in your CV</span></div>
          <p className="t-meta m-0">The letter does not claim it.</p>
          <GapQuestion requirement={g.label} />
        </article>
      ))}
      {onBase && (
        // Closed, the Style bars stay in the page for the expand animation but out of reach (inert).
        <div className="expand" data-open={style ? "true" : "false"} inert={!style || undefined}>
          <div>
            {STYLE.map((s) => (
              <PullBar key={s.key} label={s.label} hint={s.hint} requested={base[s.key] * 2 - 1} measured={base[s.key] * 2 - 1}
                stops={[-1, -0.5, 0, 0.5, 1]} onCommit={(v) => onBase({ ...base, [s.key]: (v + 1) / 2 })} />
            ))}
          </div>
        </div>
      )}
    </section>
  );
}
