import { useEffect, useRef, useState, type ReactNode } from "react";
import { aimOf, stretchText } from "../../lib/aim";
import { BAND_LABEL, EligibilityBlock } from "./Eligibility";
import { partName, SKIP_LABEL, STATE_LABEL, type InboxItem, type Profile, type SkipReason } from "../../lib/jobtypes";

/** JR-59 one-taps beside the api's skip reasons: each skips the job, labels it, and offers the follow-up (an avoid phrase, or sorting by pay). */
export type ExtraSkip = "wrong_industry" | "pay_too_low";
const EXTRA_SKIP: [ExtraSkip, string][] = [["wrong_industry", "Wrong industry"], ["pay_too_low", "Pay too low"]];
import type { Weights } from "../../lib/types";
import { FitRadar } from "../FitRadar";
import { Fold, Help } from "../bits/Help";
import { matchLabel, reasons } from "../../lib/scorewords";
import { phraseConcepts } from "../../lib/live";
import { Check, Close, External } from "../shell/Icons";
import { Panel } from "../shell/Panel";
import { Dial } from "./Dial";

const BASE = ["cv", "target", "base"];

/** Right panel: why this job scored what it did (exactly), the dials and Stretch that set it, and keep or skip. */
export function WhyJob({ it, profile, busy, onKeep, onSkip, onApplied, onWeights, onLive, live, onStretch, onLiveStretch, stretchPending, steering, tailoring, preview }: {
  /** The panel's middle (final-4 N5/N4): the selected job's cover preview, mounted by the Jobs page. */
  preview?: ReactNode;
  /** Each Stretch move, so the list re-ranks during the drag (InboxView). */
  onLiveStretch?(v: number): void;
  it: InboxItem | null; profile: Profile | null; busy: boolean;
  onKeep(): void; onSkip(r: SkipReason | ExtraSkip): void; onApplied?(): void; onWeights(w: Weights): void; onStretch(v: number): void;
  /** Stretch was released and the api's list has not landed yet. */
  stretchPending?: boolean;
  /** Every change while a spoke is dragged, and the weights the page is showing live (from the other radar too). */
  onLive?(w: Weights): void; live?: Weights | null;
  /** The stage already shows the big dials (Steer, or no job open): draw no second spider here. */
  steering?: boolean;
  /** Tailor CV is open and has its own Mark applied under the PDF: on a laptop show only that one. */
  tailoring?: boolean;
}) {
  const [w, setW] = useState<Weights>(profile?.weights ?? {});
  // The drag ends after the last onChange render, so the ref holds the weights to save.
  const wRef = useRef(w);
  wRef.current = w;
  const [stretch, setStretch] = useState(profile?.stretch ?? 0);
  const [skipping, setSkipping] = useState(false);
  const [fine, setFine] = useState(false);
  useEffect(() => { if (profile) { setW(profile.weights); setStretch(profile.stretch); } }, [profile]);
  useEffect(() => setSkipping(false), [it?.event_id]);

  const parts = it ? Object.entries(it.contributions) : [];
  const base = parts.filter(([k]) => BASE.includes(k)).reduce((a, [, v]) => a + v, 0);
  const dials = parts.filter(([k]) => !BASE.includes(k)).reduce((a, [, v]) => a + v, 0);
  const max = Math.max(0.05, ...parts.map(([, v]) => Math.abs(v)));
  const own = profile?.own_spokes ?? [];
  const topOwn = own.map((s) => [s, it?.contributions[s.id] ?? 0] as const).filter(([, v]) => v > 0).sort((a, b) => b[1] - a[1])[0]?.[0].label;
  // With dots the api has judged the label, field agreement included (core.MatchedSpoke): none means none. The
  // contributions guess is only for an item the api could not dot, or it put ROBOTICS back on a QA role.
  const matched = own.find((s) => s.id === it?.matched_spoke)?.label ?? it?.matched_interest ?? (it?.dots ? undefined : topOwn);
  // The requirement lines nearest the phrase, by shared words (the api sends no per-line distance yet).
  const nearest = (() => {
    if (!matched) return [] as string[];
    const ws = matched.toLowerCase().split(/\s+/).filter((x) => x.length > 2).map((x) => x.replace(/(ing|ers|er|s)$/, ""));
    return (it?.event.requirements ?? []).filter((r) => ws.some((x) => r.toLowerCase().includes(x))).slice(0, 2);
  })();
  // JR-67: the three CV bullets that back this job (bullet ids mapped to the profile's text), strongest first.
  const evidence = (it?.evidence ?? []).slice(0, 3).map((e) => profile?.bullets.find((b) => b.id === e.bullet_id)?.text).filter((t): t is string => !!t);
  // Once per render (it ran four times, on every move of a dial drag).
  const why = it ? reasons(it.contributions, own) : [];
  const state = it?.application?.state;
  const kept = state && state !== "new" && state !== "skipped";

  return (
    <Panel area="a-details" title="Why" titleId="why-job-title" drawer="Why">
      <div className="scroll flex flex-1 flex-col gap-4 p-4">
        {it ? (
          <div key={it.event_id} className="why-flow swap-in flex-1">
            <div>
            <p className="m-0 flex items-baseline gap-2" data-testid="match-label">
              <span className={`t-lede ${it.score >= it.threshold ? "text-match-text" : "text-soft"}`}>{matchLabel(it.score, it.threshold)}</span>
            </p>
            <ul className="why-chips m-0 mt-2 flex list-none flex-wrap gap-1 p-0" aria-label="Why this score">
              {/* Three-word chips; the sentence in the tooltip and for screen readers (final-4 N5). */}
              {why.slice(0, 2).map((r) => <li key={r.text} title={r.text} className={`pill t-label ${r.sign === "+" ? "match" : "below"}`}><span aria-hidden="true"><span className="mr-1">{r.sign}</span>{r.short}</span><span className="sr-only">{r.text}</span></li>)}
            </ul>
            </div>
            {/* The band is the chip; the ad's sentences and the checks wait one click (owner: far less text). */}
            {it.eligibility && <Fold label="Can you apply" summary={BAND_LABEL[it.eligibility.band]}><EligibilityBlock e={it.eligibility} onAbout={() => { location.hash = "#/profile"; }} /></Fold>}
            {matched && <p className="t-meta m-0" data-testid="interest"><span className="pill match t-label" title={matched}>{matched}</span>{nearest.length > 0 && <Help label={matched}><span className="flex flex-col gap-1">{nearest.map((r) => <span key={r}>{r}</span>)}</span></Help>}</p>}
            {/* Two reasons up front; the rest, the evidence and the maths wait one click each (spaceship-gap #4),
                stacked as one ruled list of folds. */}
            <div className="flex flex-col">
            {(why.length > 2 || evidence.length > 0) && (
              <Fold label="More reasons and evidence">
                {why.length > 2 && (
                  <ul className="m-0 flex list-none flex-col gap-1 p-0" aria-label="More reasons">
                    {why.slice(2).map((r) => <li key={r.text} className="t-body"><span aria-hidden="true" className="t-data mr-1">{r.sign}</span>{r.text}</li>)}
                  </ul>
                )}
                {evidence.length > 0 && (
                  <div className="flex flex-col gap-1">
                    <span className="t-label">Your strongest evidence</span>
                    <ol className="m-0 flex list-none flex-col gap-1 p-0" aria-label="Your strongest evidence">
                      {evidence.map((t) => <li key={t} className="t-meta">{t}</li>)}
                    </ol>
                  </div>
                )}
              </Fold>
            )}
            <Fold label="The maths" summary={`${it.score.toFixed(2)} against a bar of ${it.threshold.toFixed(2)}`}>
              <div className="flex flex-col gap-3">
                <p className="t-data m-0 text-ink-strong" aria-label={`Score ${it.score.toFixed(3)} equals CV and target ${base.toFixed(3)} plus dials ${dials.toFixed(3)}`}>
                  <span className="text-[22px]">{it.score.toFixed(3)}</span> = <span title="Your CV and target role">{base.toFixed(3)}</span> {dials >= 0 ? "+" : "−"} <span title="Dials">{Math.abs(dials).toFixed(3)}</span>
                </p>
            <p className="t-meta m-0">Bar {it.threshold.toFixed(2)} · {it.score >= it.threshold ? `${(it.score - it.threshold).toFixed(2)} over` : `${(it.threshold - it.score).toFixed(2)} under`}</p>
                <ul className="m-0 flex list-none flex-col gap-2 p-0" aria-label="Score parts">
                  {parts.sort((a, b) => Math.abs(b[1]) - Math.abs(a[1])).map(([k, v]) => (
                    <li key={k} className="grid grid-cols-[minmax(0,1fr)_auto] gap-x-2">
                      <span className="t-body">{partName(k)}</span>
                      <span className="t-data">{v >= 0 ? "+" : "−"}{Math.abs(v).toFixed(3)}</span>
                      <span className="col-span-2 mt-1 block h-[4px] bg-tint" aria-hidden="true">
                        <span className="block h-full" style={{ width: `${(Math.abs(v) / max) * 100}%`, background: BASE.includes(k) ? "var(--primary)" : v >= 0 ? "var(--active)" : "var(--ink-faint)" }} />
                      </span>
                    </li>
                  ))}
                </ul>
              </div>
            </Fold>
            </div>
            {preview && <div className="why-preview" data-slot="cover-preview">{preview}</div>}
            <div className="why-actions mt-auto">
              {kept ? <span className="pill match t-label"><Check size={12} />{state === "shortlist" ? "Kept" : STATE_LABEL[state!]}</span>
                : <button type="button" className="btn primary t-tab" onClick={onKeep} disabled={busy}><Check />Keep</button>}
              {kept && onApplied && state !== "applied" && state !== "interview" && <button type="button" className={`btn t-tab ${tailoring ? "show-phone" : ""}`} onClick={onApplied} disabled={busy}>Mark applied</button>}
              {!skipping ? (
                <button type="button" className="btn ghost t-tab" onClick={() => setSkipping(true)} disabled={busy}>Skip</button>
              ) : (
                <div role="group" aria-label="Why skip?" className="flex flex-wrap items-center gap-1">
                  {(Object.keys(SKIP_LABEL) as SkipReason[]).map((r) => (
                    <button key={r} type="button" className="chip t-tab" onClick={() => onSkip(r)} disabled={busy}>{SKIP_LABEL[r]}</button>
                  ))}
                  {EXTRA_SKIP.map(([r, label]) => <button key={r} type="button" className="chip t-tab" onClick={() => onSkip(r)} disabled={busy}>{label}</button>)}
                  <button type="button" className="btn icon" aria-label="Don't skip" onClick={() => setSkipping(false)}><Close /></button>
                </div>
              )}
              {(it.event.apply_url || it.event.url) && (
                <a className="btn ghost t-tab no-underline" href={it.event.apply_url || it.event.url} target="_blank" rel="noreferrer">Posting <External /></a>
              )}
            </div>
          </div>
        ) : <p className="t-meta m-0">Pick a job to see why it scored what it did.</p>}

        {/* One dial surface per tab (spaceship-gap #2): while Steer or Tailor is open the stage holds the dials,
            so the mini-radar and Stretch step aside here. */}
        {profile && !steering && !tailoring && (
          <div className="flex flex-col gap-3 border-t pt-4" style={{ borderColor: "var(--line-soft)" }}>
            <div className="flex items-center justify-between">
              <span className="t-label">Dials</span>
              {(profile.own_spokes?.length ?? 0) >= 3 && <button type="button" className="linkbtn t-meta" aria-pressed={fine} onClick={() => setFine((v) => !v)}>{fine ? "Hide fine-tune" : "Fine-tune"}</button>}
            </div>
            <FitRadar room={84} concepts={phraseConcepts(profile.own_spokes, fine)} weights={live ?? w} onChange={(x) => { setW(x); onLive?.(x); }} onDragEnd={(x) => onWeights(x ?? wRef.current)} />
            <Dial id="job-stretch" label="Stretch" value={stretch} onChange={(v) => { setStretch(v); onLiveStretch?.(v); }} onCommit={onStretch} pending={stretchPending}
              left="Interests as set" right="Interests doubled" valueText={stretchText(stretch, aimOf(profile).length > 0)} />
          </div>
        )}
      </div>
    </Panel>
  );
}
