// Cover v3 C2+C3: what the owner steers, named by the job. One PullBar per axis (the job's requirements and research
// that their CV evidences), ranked by headroom; themes the CV lacks are gaps, shown and never steered. The fill is
// where the paragraph each axis rewrites measures now; the thumb is what was asked; the delta is the last steer's
// measured change (within the dead band it reads "no change"). Tone and length sit under Style.
import { useState } from "react";
import { PullBar } from "../bits/PullBar";
import { canLeanAway, type CoverAxes as Axes, type Dials } from "../../lib/cover";

const STYLE: { key: keyof Dials; label: string; hint: string }[] = [
  { key: "warmth", label: "Tone", hint: "formal to warm" },
  { key: "technical", label: "Detail", hint: "plain to technical" },
  { key: "length", label: "Length", hint: "shorter to longer" },
];

export function CoverAxes({ data, requested, deltas, busy, base, onLean, onHover, onBase, onKnob }: {
  data: Axes | null;
  requested: Record<number, number>;
  deltas: Record<number, number | null>;
  busy: number | null;
  base: Dials;
  onLean: (axis: number, pull: number) => void;
  onHover: (axis: number | null) => void;
  onBase?: (d: Dials) => void;
  /** Adds a Spaceship dial knob for one style dial beside the playhead (it steers what is written past it). */
  onKnob?: (key: keyof Dials) => void;
}) {
  const [style, setStyle] = useState(false);
  return (
    <section className="sp-axes" aria-label="Steer this letter">
      <div className="sp-axes-head">
        <span className="ov-eyebrow">Steer, from this job</span>
        {onBase && <button type="button" className="btn ghost t-tab" aria-expanded={style} onClick={() => setStyle((v) => !v)}>Style</button>}
      </div>
      {!data ? <p className="t-meta m-0">Reading the job's themes…</p> : !data.axes.length && !data.gaps.length
        ? <p className="t-meta m-0">No themes to steer on for this job.</p> : null}
      {data?.axes.map((a) => (
        <PullBar key={a.id} label={a.label} requested={requested[a.id] ?? 0} measured={a.para_value} delta={deltas[a.id] ?? null}
          deadBand={data.dead_band} busy={busy === a.id} disabled={busy !== null && busy !== a.id}
          hint={a.evidence[0] ? `from your CV: ${a.evidence[0].text}` : undefined}
          stops={canLeanAway(a, data.dead_band) ? [-1, -0.5, 0, 0.5, 1] : [0, 0.5, 1]} onCommit={(v) => onLean(a.id, v)} onHover={(on) => onHover(on ? a.id : null)} />
      ))}
      {data?.gaps.map((g) => <PullBar key={`gap-${g.id}`} gap label={g.label} requested={0} hint="No CV evidence: not steered" />)}
      {onBase && (
        // Closed, the Style bars stay in the page for the expand animation but out of reach (inert).
        <div className="expand" data-open={style ? "true" : "false"} inert={!style || undefined}>
          <div>
            {STYLE.map((s) => (
              <PullBar key={s.key} label={s.label} hint={s.hint} requested={base[s.key] * 2 - 1} measured={base[s.key] * 2 - 1}
                stops={[-1, -0.5, 0, 0.5, 1]} onCommit={(v) => onBase({ ...base, [s.key]: (v + 1) / 2 })} />
            ))}
            {onKnob && (
              <p className="sp-axes-knobs t-meta">Dial knob at the playhead:{" "}
                {STYLE.map((s) => <button key={s.key} type="button" className="btn ghost t-tab"
                  aria-label={`Add a ${s.key} knob`} onClick={() => onKnob(s.key)}>+{s.label}</button>)}
              </p>
            )}
          </div>
        </div>
      )}
    </section>
  );
}
