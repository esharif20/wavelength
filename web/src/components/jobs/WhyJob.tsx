import { useEffect, useId, useRef, useState, type ReactNode } from "react";
import { FIT_BAR, fitScore } from "../../lib/fit";
import { aimOf, stretchText } from "../../lib/aim";
import { BAND_LABEL, EligibilityBlock, PayLabel, payText } from "./Eligibility";
import { partName, SKIP_LABEL, STATE_LABEL, type InboxItem, type Pay, type Profile, type SkipReason } from "../../lib/jobtypes";

/** JR-59 one-taps beside the api's skip reasons: each skips the job, labels it, and offers the follow-up (an avoid phrase, or sorting by pay). */
export type ExtraSkip = "wrong_industry" | "pay_too_low";
const EXTRA_SKIP: [ExtraSkip, string][] = [["wrong_industry", "Wrong industry"], ["pay_too_low", "Pay too low"]];
import type { Weights } from "../../lib/types";
import { FitRadar } from "../FitRadar";
import { Help } from "../bits/Help";
import { reasons } from "../../lib/scorewords";
import { age, postedKnown } from "../../lib/jobs";
import { matchLevel, type MatchLevel } from "../bits/CompanyMark";
import { roleType, ROLE_LABEL, type RoleType } from "../../lib/roletype";
import { CountUp } from "../fx/CountUp";
import { FadeContent } from "../fx/FadeContent";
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

  const level = it ? matchLevel(it.score, it.threshold) : "below";
  const pill = PILL[level];
  const ev = it?.event;
  const place = ev?.location?.city || ev?.location?.raw || "";
  const pay = (it as { pay?: Pay } | null)?.pay ?? (ev?.salary ? ev.salary as Pay : undefined);
  const role = ev ? roleType(ev.title, ev.seniority) : "unstated";

  return (
    <Panel area="a-details" title="Job overview" titleId="why-job-title" drawer="Job">
      <div className="scroll flex flex-col pb-4">
        {it && ev ? (
          <FadeContent k={it.event_id} className="ov">
            <span className="ov-eyebrow">{ev.company?.name ?? "Company not given"}</span>
            <h2 className="ov-title ov-title-job">{ev.title}</h2>
            <p className="m-0 flex flex-wrap items-center gap-2">
              <span className={`pill ${pill.cls}`} data-testid="match-label">{pill.word}</span>
              {matched && <span className="pill t-label" data-testid="interest" title={matched}>{matched}</span>}
              {matched && nearest.length > 0 && <Help label={matched}><span className="flex flex-col gap-1">{nearest.map((r) => <span key={r}>{r}</span>)}</span></Help>}
            </p>
            {why[0] && <p className="ov-text m-0">{why[0].text}.</p>}
            <dl className="kv" aria-label="About this job">
              {role !== "unstated" && <><dt>Level</dt><dd>{role === "experienced" ? "Experienced" : ROLE_LABEL[role as RoleType] ?? role}</dd></>}
              {place && <><dt>Place</dt><dd>{place}</dd></>}
              {ev.remote && ev.remote !== "unknown" && <><dt>Work mode</dt><dd>{MODE[ev.remote]}</dd></>}
              <dt>Pay</dt><dd>{payText(pay) ? <PayLabel pay={pay} /> : <span className="text-soft">Not stated</span>}</dd>
              <dt>Posted</dt><dd>{postedKnown(ev.published_at) ? age(ev.published_at) : <span className="text-soft">No date</span>}</dd>
              {/* QA fixes 6: one 0 to 100 scale everywhere (Tailor reads the same way); the raw score is under The maths. */}
              <dt>Match</dt><dd><CountUp to={fitScore(it.score, it.threshold)} decimals={0} suffix=" of 100" className="t-num text-ink-strong" /> <span className="text-soft">needs {FIT_BAR}</span>{" "}
                <Help label="the match score">Out of 100: how close this job is to your CV, your target role and your dials, against your bar. Your bar is always 60, so 60 or more is kept. The maths, below, shows the parts.</Help></dd>
            </dl>
            <div className="why-actions">
              {kept ? <span className="pill t-label"><Check size={12} />{state === "shortlist" ? "Kept" : STATE_LABEL[state!]}</span>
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
              {(ev.apply_url || ev.url) && (
                <a className="btn ghost t-tab no-underline" href={ev.apply_url || ev.url} target="_blank" rel="noreferrer">Posting <External /></a>
              )}
            </div>
            {preview && <div className="why-preview" data-slot="cover-preview">{preview}</div>}
            <div className="ov-folds">
              {it.eligibility && <Expand label="Can you apply" summary={BAND_LABEL[it.eligibility.band]}><EligibilityBlock e={it.eligibility} onAbout={() => { location.hash = "#/profile"; }} /></Expand>}
              {(why.length > 0 || evidence.length > 0) && (
                <Expand label="Reasons and evidence">
                  {/* Our own reasons, not the ad: not selectable, so they never lead a letter (cover feel 2). */}
                  <ul className="m-0 flex list-none flex-col gap-1 p-0 select-none" aria-label="Why this score">
                    {why.map((r) => <li key={r.text} className="ov-text"><span aria-hidden="true" className="t-data mr-1">{r.sign}</span>{r.text}</li>)}
                  </ul>
                  {evidence.length > 0 && (
                    // Cover feel 2: a CV line selected here leads an open cover letter ("draw on", from your CV).
                    <ol className="steps mt-3" aria-label="Your strongest evidence" data-lead-source="cv">
                      {evidence.map((t, i) => <li key={t} className="step" style={{ ["--i" as string]: i }}><span className="step-n" aria-hidden="true">{i + 1}</span><span className="step-s text-ink">{t}</span></li>)}
                    </ol>
                  )}
                </Expand>
              )}
              <Expand label="The maths" summary={`${fitScore(it.score, it.threshold)} of 100, needs ${FIT_BAR}`}>
                <div className="flex flex-col gap-3">
                  <p className="t-data m-0 text-ink-strong" aria-label={`Score ${it.score.toFixed(3)} equals CV and target ${base.toFixed(3)} plus dials ${dials.toFixed(3)}`}>
                    <span className="text-[22px]">{it.score.toFixed(3)}</span> = <span title="Your CV and target role">{base.toFixed(3)}</span> {dials >= 0 ? "+" : "−"} <span title="Dials">{Math.abs(dials).toFixed(3)}</span>
                  </p>
                  <p className="t-meta m-0">Needs {FIT_BAR} of 100 (bar {it.threshold.toFixed(2)}; each 0.01 of score is 2 points above it, 3 below) · {it.score >= it.threshold ? `${fitScore(it.score, it.threshold) - FIT_BAR} over` : `${FIT_BAR - fitScore(it.score, it.threshold)} under`}</p>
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
              </Expand>
            </div>
          </FadeContent>
        ) : <p className="ov-text m-0 p-4">Pick a job to see why it scored what it did.</p>}

        {/* One dial surface per tab (spaceship-gap #2): while Steer or Tailor is open the stage holds the dials,
            so the mini-radar and Stretch step aside here. */}
        {profile && !steering && !tailoring && (
          <div className="flex flex-col gap-3 border-t p-4" style={{ borderColor: "var(--line-soft)" }}>
            <div className="flex items-center justify-between">
              <span className="ov-eyebrow">Dials</span>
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

/** The verdict as one pill: Good, Stretch or Not a fit (strong and good both read Good; the number is in Match). */
const PILL: Record<MatchLevel, { word: string; cls: string }> = {
  strong: { word: "Good", cls: "" }, good: { word: "Good", cls: "" }, stretch: { word: "Stretch", cls: "warn" }, below: { word: "Not a fit", cls: "bad" },
};
const MODE: Record<string, string> = { remote: "Remote", hybrid: "Hybrid", onsite: "On site" };

/**
 * A folded section on the scaffold's .expand (grid rows 0fr to 1fr): no height is measured and the panel ends where
 * its content does. The body is mounted only while open or animating: a closed body kept in the layout re-rendered
 * and laid out on every move of a dial drag (6x trace, 2026-12-04). `want` is what the owner asked for, and what
 * screen readers get at once; `open` follows a frame later so the rows can animate from 0fr.
 */
export function Expand({ label, summary, children, start = false }: { label: string; summary?: ReactNode; children: ReactNode; start?: boolean }) {
  const [want, setWant] = useState(start);
  const [open, setOpen] = useState(start);
  const [mounted, setMounted] = useState(start);
  const id = useId();
  useEffect(() => {
    if (want) {
      setMounted(true);
      const f = requestAnimationFrame(() => setOpen(true));
      return () => cancelAnimationFrame(f);
    }
    setOpen(false);
    // Unmount once the fold has closed (the scaffold's --d-mid is .42 s; 0 under reduced motion).
    const t = window.setTimeout(() => setMounted(false), 450);
    return () => window.clearTimeout(t);
  }, [want]);
  return (
    <div className="ov-fold">
      <button type="button" className="fold-btn" aria-expanded={want} aria-controls={id} onClick={() => setWant(!want)}>
        <span aria-hidden="true" className={`fold-chev ${want ? "is-open" : ""}`}>›</span>
        <span className="t-label">{label}</span>
        {summary && !want && <span className="t-meta truncate"><span className="sr-only">: </span>{summary}</span>}
      </button>
      <div className="expand" data-open={open}>
        <div id={id} inert={!want} aria-hidden={!want}>{(mounted || want) && <div className="pb-3 pt-1">{children}</div>}</div>
      </div>
    </div>
  );
}

/** A 0 to 1 score on the 0 to 100 scale the owner reads everywhere. */
