import { memo, startTransition, useCallback, useEffect, useMemo, useRef, useState } from "react";
import { PdfSheet } from "./ProfileView";
import { PdfView } from "../editor/PdfView";
import { isNetworkError } from "../editor/client";
import { Help } from "../bits/Help";
import { dragged } from "./FirstRun";
import { useGhost } from "./IdleStage";
import type { Bullet, RenderResult, TailoredBullet, Tailoring } from "../../lib/jobtypes";
import { bulletsAsTex, substitute } from "../../lib/tex";
import { Mark, Working } from "../bits";
import { Download } from "../shell/Icons";
import { SampleNote, Tabs, tabPanelProps } from "../shell/Panel";
import { Dial } from "./Dial";
import { BulletDiff } from "./BulletDiff";
import { DiffText } from "../stream";
import { sounds, xOf } from "../../lib/sound/sounds";
import { useJobs } from "./JobRadar";
import { FitRadar } from "../FitRadar";
import { altsFor, cycleAlt, pickSteps, refusedWhy, rungAt, shownRung, spokeId, SPIDER_MAX, type Alts } from "../../lib/spider";
import type { Concept, Weights } from "../../lib/types";

/** A choice per bullet: a ladder step, or null for "keep my original". Undefined = not decided yet. */
type Choice = number | null | undefined;
const STEP_NAMES = ["Closest to you", "Mostly you", "Halfway", "Mostly the job", "Closest to the job"];
const linesOf = (s: string) => Math.ceil(s.length / 95);

/**
 * The step in one short line, numbers instead of phrases: how much closer to the job, and its lines against the
 * bullet's budget; a refused step says what it added and which step shows instead.
 */
export function stepLine(b: TailoredBullet, p: number, q: number, step: TailoredBullet["ladder"][number], refused: TailoredBullet["ladder"][number] | null): string {
  if (refused) return `Step ${p + 1} refused: ${refusedWhy(refused.guard)}. Showing ${q === 0 ? "your original" : `step ${q + 1}`}.`;
  if (q === 0) return "Your wording";
  const d = step.fit - b.ladder[0].fit;
  const n = linesOf(step.text);
  const parts = [`${Math.abs(d) < 0.005 ? "Same fit" : d > 0 ? `Closer +${d.toFixed(2)}` : `Further −${Math.abs(d).toFixed(2)}`}`,
    n > b.lines_budget ? `${n} lines (${b.lines_budget} allowed)` : `${n} line${n === 1 ? "" : "s"}`];
  if (step.guard.ok && step.adds_facts) parts.push("adds detail");
  if (step.draws_on?.bullet_id === null) parts.push("no CV bullet behind it");
  return parts.join(" · ");
}
/** A failed tailoring's reason (tailor service `fail(...)`) in plain words. */
export function failedWhy(reason?: string): string {
  if (reason === "budget") return "Today's AI budget is used up; it resets at midnight UTC.";
  if (reason === "job_missing") return "The job ad is no longer stored, so there was nothing to tailor to.";
  if (reason === "cv_missing") return "Your CV file is missing; upload it again on the Profile page.";
  if (reason === "bad_input") return "The job ad or your CV file couldn't be read.";
  if (reason?.startsWith("latex")) return "Your CV didn't compile, so no bullets were rewritten.";
  return "Tailoring failed after several tries.";
}

/** The tailor editor: a Me ↔ Job dial per bullet (instant, no network), the .tex with changes marked, and a preview. */
export function TailorEditor({ eventId, title, bullets, requirements = [], onApplied }: { eventId: string; title: string; bullets: Bullet[]; requirements?: string[]; onApplied?(): void }) {
  const { api, sample } = useJobs();
  const [t, setT] = useState<Tailoring | null>(null);
  const [err, setErr] = useState<string | null>(null);
  const [tex, setTex] = useState<string | null>(null);
  // True when GET /profile/cv failed and the source view is rebuilt from the parsed bullets.
  const [partial, setPartial] = useState(false);
  const [sel, setSel] = useState(0);
  const [pos, setPos] = useState<Record<string, number>>({});
  const [choice, setChoice] = useState<Record<string, Choice>>({});
  // Which alternative each rung shows (JR-68c): written with the ladder, so cycling is local.
  const [alts, setAlts] = useState<Alts>({});
  const [view, setView] = useState<"page" | "pdf">("pdf");
  const [showTex, setShowTex] = useState(false);
  const [showSpider, setShowSpider] = useState(false);
  // The open spider takes the stage's full width below the bullets, so bring it into view when it opens.
  const spiderRef = useRef<HTMLElement>(null);
  useEffect(() => {
    if (!showSpider) return;
    const reduce = typeof window.matchMedia === "function" && window.matchMedia("(prefers-reduced-motion: reduce)").matches;
    // Only the stage's own scroller moves; scrollIntoView would also scroll the page and push the top bar away.
    const el = spiderRef.current, sc = el?.closest(".scroll");
    if (!el || !sc) return;
    const top = sc.scrollTop + el.getBoundingClientRect().top - sc.getBoundingClientRect().top - 8;
    sc.scrollTo?.({ top, behavior: reduce ? "auto" : "smooth" });
  }, [showSpider]);
  const [sw, setSw] = useState<Weights>({});
  // Undo for a requirement-dial drag (spaceship-gap #5): what the dials and picks were before it.
  const swBefore = useRef<{ sw: Weights; choice: Record<string, Choice> } | null>(null);
  const [swUndo, setSwUndo] = useState<{ sw: Weights; choice: Record<string, Choice> } | null>(null);
  const ghost = useGhost("wl.ghost.tailor");
  const [applied, setApplied] = useState<{ busy: boolean; done: boolean; err?: string }>({ busy: false, done: false });
  const [render, setRender] = useState<{ busy: boolean; out?: RenderResult; err?: string }>({ busy: false });
  // The stage's paper: the render's bytes drawn in place (double-buffered), so a new render replaces the page
  // without the iframe's blank reload. Without the editor api (the sample) the iframe stays.
  const [paper, setPaper] = useState<ArrayBuffer | null>(null);
  const editorApi = api.cvEditor;
  useEffect(() => {
    if (!render.out?.pdf_url || !editorApi || sample) return;
    const ac = new AbortController();
    editorApi.tailoredPdf(eventId, ac.signal).then(setPaper, () => setPaper(null));
    return () => ac.abort();
  }, [render.out?.pdf_url, editorApi, sample, eventId]);

  const root = useRef<HTMLDivElement>(null);
  const lastWheel = useRef(0);
  // Set when this editor watched the ladder go from pending to ready: the ready cue plays once.
  const [justReady, setJustReady] = useState(false);
  const waited = useRef(false);
  // The ladder is written in the background after Shortlist; poll until it is ready.
  useEffect(() => {
    let off = false, timer = 0;
    const load = () => api.tailoring(eventId).then((x) => {
      if (off) return;
      if (x.status === "pending") waited.current = true;
      else if (x.status === "ready" && waited.current) { waited.current = false; setJustReady(true); sounds.ladderReady(xOf(root.current)); }
      setT(x); setErr(null);
      if (x.status === "pending") timer = window.setTimeout(load, 3000);
    }, (e: { code?: string; message?: string }) => {
      if (off) return;
      if (e.code === "not_found") { waited.current = true; timer = window.setTimeout(load, 3000); setT(null); }
      else setErr(isNetworkError(e.message ?? "") ? "Couldn't reach Wavelength to load the tailoring. Check your connection, then open Tailor CV again." : e.message ?? "Couldn't load the tailoring.");
    });
    load();
    return () => { off = true; window.clearTimeout(timer); };
  }, [api, eventId]);
  useEffect(() => {
    let off = false;
    api.cvSource().then((s) => { if (!off) { setTex(s); setPartial(false); } }, () => { if (!off) { setTex(bulletsAsTex(bullets)); setPartial(true); } });
    return () => { off = true; };
  }, [api, bullets]);

  // The centre is the compiled CV: render once the ladder is ready, then again a second after each accepted step.
  // (The sample has no latex service, so it only renders on the button.)
  const renderRef = useRef<() => void>(() => {});
  const chosenKey = JSON.stringify([choice, alts]);
  const ready = t?.status === "ready" && (t.bullets?.length ?? 0) > 0;
  const auto = useRef(0);
  useEffect(() => {
    if (!ready || sample) return;
    window.clearTimeout(auto.current);
    auto.current = window.setTimeout(() => renderRef.current(), 1000);
    return () => window.clearTimeout(auto.current);
  }, [ready, chosenKey, sample]);

  const tb = t?.bullets ?? [];
  const spokes: Concept[] = requirements.slice(0, SPIDER_MAX).map((r, i) => ({ id: spokeId(i), name: r.length > 40 ? `${r.slice(0, 38).trimEnd()}…` : r, description: r, max_weight: 1 }));
  const cur: TailoredBullet | undefined = tb[sel];
  const p = cur ? pos[cur.bullet_id] ?? 0 : 0;
  const moveTo = (v: number) => {
    if (!cur) return;
    const n = Math.round(v);
    if (n === p) return;
    // A transition: the step card, paper and .tex follow in interruptible slices; LadderDial already moved.
    startTransition(() => setPos((was) => ({ ...was, [cur.bullet_id]: n })));
    const s = cur.ladder[n];
    // Real events only: the dial crossed a step, and that step is one the guard rejects.
    if (!s.guard.ok || !s.guard.claim_ok) sounds.rejected(xOf(root.current)); else sounds.step(n, 4, xOf(root.current));
  };

  // What the page shows: accepted steps for every bullet, and the dial's step for the one being edited.
  const shown = useMemo(() => {
    const out: Record<string, string> = {};
    for (const b of tb) {
      const c = choice[b.bullet_id];
      if (b === cur && c === undefined) out[b.bullet_id] = rungAt(b, p, alts).text;
      else if (typeof c === "number") out[b.bullet_id] = rungAt(b, c, alts).text;
    }
    return out;
  }, [tb, choice, cur, p, alts]);
  const source = useMemo(() => (tex ? substitute(tex, Object.fromEntries(tb.map((b) => [b.bullet_id, b.original])), shown) : []), [tex, tb, shown]);

  // Stable, so the memoised .tex lines skip re-rendering when only the step moved.
  const tbRef = useRef(tb);
  tbRef.current = tb;
  const pickBullet = useCallback((id: string) => { const i = tbRef.current.findIndex((b) => b.bullet_id === id); if (i >= 0) setSel(i); }, []);

  if (err) return <p role="alert" className="t-body m-0 p-4 text-fault">{err}</p>;
  if (!t || t.status === "pending") {
    // The dial is drawn but held, with a ready ring, until the ladder lands; then every step is local.
    return (
      <div className="tailor-bar" ref={root}>
        <Working status="working" label="Writing tailored bullets for this job" />
        <p className="t-meta">Each bullet gets five versions, from your wording to the job's. This takes under a minute.</p>
        <div className="max-w-[240px]">
          <Dial id="ladder" label="Me ↔ Job" value={0} min={0} max={4} steps={5} onChange={() => {}} disabled pending
            left="Me" right="Job" valueText="Writing the five versions" />
        </div>
      </div>
    );
  }
  if (t.status === "failed") return <p role="alert" className="t-body m-0 p-4">{failedWhy(t.reason)} Your CV stays as it is.</p>;
  if (tb.length === 0) return <p className="t-body m-0 p-4">No tailored bullets this time: none of your bullets matched this job's requirements. Your CV stays as it is.</p>;

  // e2e-live #8: a refused rung shows the nearest rung that passed (q), and says why p was refused.
  const { at: q, refused } = shownRung(cur!, p);
  const step = rungAt(cur!, q, alts);
  const nAlts = cur!.ladder[q].alternatives?.length ?? 0;
  const altAt = (alts[`${cur!.bullet_id}:${q}`] ?? 0) + 1;
  const cycle = (by: number) => { if (nAlts > 1) { setAlts(cycleAlt(cur!, q, alts, by)); sounds.step(q, 4, xOf(root.current)); } };
  const blocked = !step.guard.ok || !step.guard.claim_ok;
  // JR-68b: the CV bullet this version is closest to (our embedder, computed with the ladder).
  const drawsText = step.draws_on?.bullet_id ? bullets.find((b) => b.id === step.draws_on!.bullet_id)?.text ?? tb.find((b) => b.bullet_id === step.draws_on!.bullet_id)?.original : undefined;
  const accept = () => setChoice({ ...choice, [cur!.bullet_id]: shownRung(cur!, p).at });
  const keep = () => setChoice({ ...choice, [cur!.bullet_id]: null });
  const chosen = Object.fromEntries(Object.entries(choice).filter((e): e is [string, number] => typeof e[1] === "number"));
  const doRender = async () => {
    setRender({ busy: true });
    try { setRender({ busy: false, out: await api.render(eventId, chosen, altsFor(chosen, alts)) }); if (!sample) setView("pdf"); }
    catch (e) { setRender({ busy: false, err: renderWhy(e instanceof Error ? e.message : "") }); }
  };
  renderRef.current = () => void doRender();
  const markApplied = async () => {
    setApplied({ busy: true, done: false });
    try { await api.setApplication(eventId, { state: "applied" }); setApplied({ busy: false, done: true }); onApplied?.(); }
    catch (e) { setApplied({ busy: false, done: false, err: e instanceof Error && isNetworkError(e.message) ? "Not marked: couldn't reach Wavelength. Check your connection and press Mark applied again." : e instanceof Error ? e.message : "That didn't save." }); }
  };
  const texOut = source.map((l) => l.text).join("\n");

  return (
    <div className="tailor" ref={root}>
      <div className="tailor-bar">
        {justReady && <p className="t-meta stream m-0 mb-2" role="status"><span className="land">Ladder ready: five versions of each bullet.</span></p>}
        <div className="flex flex-wrap items-center gap-2" role="group" aria-label="Bullets">
          {tb.map((b, i) => {
            const c = choice[b.bullet_id];
            return (
              <button key={b.bullet_id} type="button" aria-pressed={i === sel} onClick={() => setSel(i)} className={`chip t-tab ${i === sel ? "is-on" : ""}`}>
                <Mark status={c === undefined ? "pending" : "done"} size={14} label={c === undefined ? undefined : <span className="sr-only">{c === null ? "original kept" : `step ${c + 1} accepted`}</span>} />
                Bullet {i + 1}
              </button>
            );
          })}
          <span className="t-meta ml-auto">{Object.values(choice).filter((c) => c !== undefined).length}/{tb.length} decided</span>
        </div>
        <div className="tl-grid">
          <LadderDial key={cur!.bullet_id} value={p} onMove={moveTo} ghost={ghost.on} onGhostDone={ghost.done}
            marks={cur!.ladder.map((s) => (!s.guard.ok || !s.guard.claim_ok ? "fault" : s.adds_facts ? "warn" : null))} />
          <div tabIndex={nAlts > 1 ? 0 : undefined} aria-label={nAlts > 1 ? `Version ${altAt} of ${nAlts} for step ${q + 1}; up and down arrows switch` : undefined}
            onKeyDown={nAlts > 1 ? (e) => { if (e.key === "ArrowDown" || e.key === "ArrowUp") { e.preventDefault(); cycle(e.key === "ArrowDown" ? 1 : -1); } } : undefined}
            onWheel={nAlts > 1 ? (e) => {
              // A trackpad sends dozens of wheel events per swipe: one switch per 300 ms.
              if (Math.abs(e.deltaY) < 20 || e.timeStamp - lastWheel.current < 300) return;
              lastWheel.current = e.timeStamp; cycle(e.deltaY > 0 ? 1 : -1);
            } : undefined}>
            <Wants b={cur!} covered={step.addresses ?? []} requirements={requirements} />
            {/* The step as a change to the owner's own words: struck red is gone, underlined green is new. */}
            <p className="t-body m-0 text-ink-strong" aria-live="polite"><BulletDiff from={cur!.original} to={step.text} /></p>
            <p className={`t-meta m-0 mt-1 ${refused ? "text-fault" : ""}`}>{stepLine(cur!, p, q, step, refused)}</p>
            {nAlts > 1 && (
              <div className="mt-1 flex items-center gap-1" role="group" aria-label="Versions of this step">
                <button type="button" className="btn ghost t-tab" aria-label="Previous version" onClick={() => cycle(-1)}>‹</button>
                <span className="t-data">version {altAt} of {nAlts}</span>
                <button type="button" className="btn ghost t-tab" aria-label="Next version" onClick={() => cycle(1)}>›</button>
              </div>
            )}
            <details className="tl-maths mt-1">
              <summary className="t-meta cursor-pointer">Show the maths</summary>
              <dl className="facts mt-1">
                <dt>Fit</dt><dd className="t-data">{cur!.ladder[0].fit.toFixed(2)} to {step.fit.toFixed(2)} ({step.fit >= cur!.ladder[0].fit ? "+" : "−"}{Math.abs(step.fit - cur!.ladder[0].fit).toFixed(2)})</dd>
                <dt>Lines</dt><dd className="t-data">{linesOf(step.text)} of {cur!.lines_budget}</dd>
                {step.why && <><dt>Edit</dt><dd className="t-meta">{step.why}</dd></>}
                {q > 0 && step.draws_on && (drawsText
                  ? <><dt>Draws on</dt><dd className="t-meta">{drawsText} <span className="t-data">({step.draws_on.score.toFixed(2)})</span></dd></>
                  : step.draws_on.bullet_id === null && <><dt>Draws on</dt><dd className="t-meta">no CV bullet <span className="t-data">({step.draws_on.score.toFixed(2)})</span></dd></>)}
              </dl>
              {requirements.length > 0 && step.addresses && <Addresses ids={step.addresses} requirements={requirements} />}
            </details>
            <div className="mt-2 flex flex-wrap gap-2">
              {q > 0 && <button type="button" className="btn primary t-tab" onClick={accept} disabled={blocked} aria-describedby={blocked ? "blocked-why" : undefined}>Accept step {q + 1}</button>}
              <button type="button" className="btn ghost t-tab" onClick={keep}>Keep my original</button>
              {blocked && <span id="blocked-why" className="t-meta self-center">Not backed by your CV</span>}
            </div>
          </div>
        </div>
        <ul className="tl-overview m-0 list-none p-0" aria-label="Where each bullet stands">
          {tb.map((b, i) => {
            const c = choice[b.bullet_id];
            return (
              <li key={b.bullet_id} className={i === sel ? "is-cur" : ""}>
                <button type="button" className="linkbtn t-label" aria-label={`Go to bullet ${i + 1}`} onClick={() => setSel(i)}>Bullet {i + 1}</button>
                <span className="t-meta"> {c === undefined ? "not decided" : c === null ? "original kept" : `step ${c + 1} accepted`}</span>
                <p className="t-meta m-0 text-ink"><BulletDiff from={b.original} to={typeof c === "number" ? rungAt(b, c, alts).text : b.original} /></p>
              </li>
            );
          })}
        </ul>
      </div>

      <div className={`tailor-split ${showTex || showSpider ? "" : "one"}`}>
        {showSpider && (
          <section ref={spiderRef} aria-label="Requirement dials" className="tailor-pane pane-spider">
            <h3 className="t-label m-0 px-3 py-2">Requirement dials <span className="t-meta normal-case">· drag one out to lean every bullet toward it</span><Help label="the requirement dials">Each dial is one of the job's requirements. Moving one picks, for every bullet, the already-written version that addresses it most; nothing is rewritten and nothing is sent. Versions your CV can't back, or that run over the line budget, are never picked.</Help></h3>
            <div className="min-h-0 flex-1 overflow-hidden px-2">
              <FitRadar concepts={spokes} weights={sw} room={110}
                onChange={(w) => { if (!swBefore.current) swBefore.current = { sw, choice }; setSw(w); setChoice(pickSteps(tb, w, spokes.length)); }}
                onDragEnd={() => { if (swBefore.current) setSwUndo(swBefore.current); swBefore.current = null; dragged(); }} />
            </div>
            <ul className="scroll m-0 max-h-[160px] list-none px-3 pb-2" aria-label="Bullets the dials changed">
              {tb.filter((b) => typeof choice[b.bullet_id] === "number").map((b) => (
                <li key={b.bullet_id} className="t-meta border-t py-1 text-ink" style={{ borderColor: "var(--line-soft)" }}><BulletDiff from={b.original} to={rungAt(b, choice[b.bullet_id] as number, alts).text} /></li>
              ))}
            </ul>
            <div className="flex gap-2 px-3 pb-3">
              {swUndo && <button type="button" className="btn t-tab" onClick={() => { setSw(swUndo.sw); setChoice(swUndo.choice); setSwUndo(null); }}>Undo drag</button>}
              <button type="button" className="btn ghost t-tab" onClick={() => { setSw({}); setChoice({}); setSwUndo(null); }}>Reset dials</button>
            </div>
          </section>
        )}
        {showTex && !showSpider && <section aria-label="CV source" className="tailor-pane">
          <h3 className="t-label m-0 px-3 py-2">{partial ? "Your bullet lines (.tex)" : "cv.tex"} <span className="t-meta normal-case">· read only</span></h3>
          <TexSource lines={source} cur={cur!.bullet_id} onPick={pickBullet} />
        </section>}
        <section aria-label="Preview" className="tailor-pane pane-preview">
          <div className="flex flex-wrap items-center gap-2 px-3 py-2">
            <Tabs<"page" | "pdf"> idPrefix="pv" label="Preview" value={view} onChange={setView}
              tabs={[{ id: "pdf", label: "PDF", disabled: !render.out?.pdf_url }, { id: "page", label: "Text" }]} />
            <span className="ml-auto" />
            {requirements.length > 0 && <button type="button" className="btn ghost t-tab" aria-pressed={showSpider} onClick={() => setShowSpider((v) => !v)}>{showSpider ? "Hide requirement dials" : "Lean all bullets"}</button>}
            <button type="button" className="btn ghost t-tab" aria-pressed={showTex} onClick={() => setShowTex((v) => !v)}>{showTex ? "Hide .tex" : "Show .tex"}</button>
            <button type="button" className="btn primary t-tab" onClick={() => void doRender()} disabled={render.busy} aria-label="Render PDF">{render.busy ? "Rendering…" : "Render PDF"}</button>
          </div>
          <div {...tabPanelProps("pv", view)} className="scroll min-h-0 flex-1 px-3 pb-3">
            {view === "pdf" && render.out?.pdf_url ? (
              paper
                ? <div className="grid h-full min-h-[480px]"><PdfView pdf={paper} label={`Tailored CV for ${title}, as it prints`} /></div>
                : <PdfSheet title={`Tailored CV for ${title}`} url={render.out.pdf_url} pages={render.out.pages} />
            ) : (
              <Paper bullets={bullets} shown={shown} />
            )}
          </div>
          <div className="flex flex-wrap items-center gap-2 border-t px-3 py-2" style={{ borderColor: "var(--line-soft)" }}>
            {render.out && (
              <span className="t-meta" role="status" aria-label="Render result">
                {render.out.pages} page{render.out.pages === 1 ? "" : "s"}{render.out.overflow_lines > 0 ? `, ${render.out.overflow_lines} line${render.out.overflow_lines === 1 ? "" : "s"} over` : ", fits"}
              </span>
            )}
            {render.err && <span role="alert" className="t-meta text-fault">{render.err}</span>}
            {sample && render.out && <SampleNote>No PDF in the sample</SampleNote>}
            {applied.err && <span role="alert" className="t-meta text-fault">{applied.err}</span>}
            <span className="ml-auto" />
            {applied.done ? <span className="pill match t-label">Applied</span>
              : <button type="button" className="btn t-tab" onClick={() => void markApplied()} disabled={applied.busy}>{applied.busy ? "Saving…" : "Mark applied"}</button>}
            <a className="btn ghost t-tab no-underline" download="cv-tailored.tex" href={`data:text/x-tex;charset=utf-8,${encodeURIComponent(texOut)}`}><Download />Download .tex</a>
            {render.out?.pdf_url && <a className="btn t-tab no-underline" href={render.out.pdf_url} download target="_blank" rel="noreferrer"><Download />Download PDF</a>}
          </div>
        </section>
      </div>
    </div>
  );
}

/** A bullet's text on the page view: when the spider or the dial swaps its version, only the words that differ land. */
/**
 * The Me <-> Job dial with its own live position: a drag re-renders only this, and the editor follows through a
 * transition. Re-rendering the whole editor inside the pointer event cost 12 to 17 ms of script at 6x CPU, which
 * the throttled thread turned into an 80 to 100 ms frame (lag trace).
 */
function LadderDial({ value, onMove, ghost, onGhostDone, marks }: {
  value: number; onMove(n: number): void; ghost: boolean; onGhostDone(): void; marks: ("fault" | "warn" | null)[];
}) {
  const [live, setLive] = useState(value);
  // While the pointer is down, the editor's value lags the thumb (it follows in a transition, and may commit a
  // step the thumb has already left), so it only takes over when no drag is running.
  const dragging = useRef(false);
  useEffect(() => { if (!dragging.current) setLive(value); }, [value]);
  return (
    <Dial id="ladder" label="Me ↔ Job" value={live} min={0} max={4} steps={5}
      onChange={(v) => { const n = Math.round(v); dragging.current = true; setLive(n); onMove(n); }}
      // dragged() on release, not on the first move: it removes the first-run strip above the stage, and
      // that relaid the whole stage (165 ms on a 6x-throttled CPU) in the middle of the drag.
      onCommit={() => { dragging.current = false; dragged(); }} ghost={ghost} onGhostDone={onGhostDone}
      left="Me" right="Job" valueText={`Step ${live + 1} of 5, ${STEP_NAMES[live].toLowerCase()}`} marks={marks} />
  );
}

/**
 * What the job wants from this bullet: the one or two requirements its ladder moves toward (those the top passing
 * step covers and the original does not), lit when the step shown covers them. Owner: "hard to understand what
 * the job wants".
 */
export function wantsOf(b: TailoredBullet): number[] {
  let top = b.ladder.length - 1;
  while (top > 0 && !(b.ladder[top].guard.ok && b.ladder[top].guard.claim_ok)) top--;
  const had = new Set(b.ladder[0].addresses ?? []);
  const end = b.ladder[top].addresses ?? [];
  const gained = end.filter((i) => !had.has(i));
  return (gained.length ? gained : end).slice(0, 2);
}

function Wants({ b, covered, requirements }: { b: TailoredBullet; covered: number[]; requirements: string[] }) {
  const ids = wantsOf(b).filter((i) => requirements[i]);
  if (!ids.length) return null;
  const on = new Set(covered);
  return (
    <ul className="m-0 mb-2 flex list-none flex-wrap items-center gap-1 p-0" aria-label="What the job wants">
      <li className="t-label mr-1" aria-hidden="true">Covers</li>
      {ids.map((i) => (
        <li key={i} title={requirements[i]} className={`pill t-meta ${on.has(i) ? "match" : "below"}`} style={{ maxWidth: "16rem" }}>
          <span className="truncate">{requirements[i]}</span><span className="sr-only">{on.has(i) ? ", covered" : ", not yet"}</span>
        </li>
      ))}
    </ul>
  );
}

/**
 * The requirements a version answers: three in body type, the rest behind "N more". Full-width monospace chips
 * for all 8 of 14 pushed the PDF actions out of the pane at 1280 (final-live).
 */
function Addresses({ ids, requirements }: { ids: number[]; requirements: string[] }) {
  const [all, setAll] = useState(false);
  const hit = ids.filter((i) => requirements[i]);
  const shown = all ? hit : hit.slice(0, 3);
  return (
    <div className="mt-2 flex flex-col gap-1">
      <span className="t-meta">Addresses {ids.length} of {requirements.length}:</span>
      {hit.length === 0 ? <span className="t-meta">none of the job's requirements</span> : (
        <ul className="m-0 flex list-none flex-col gap-1 p-0" aria-label="Requirements this version addresses">
          {shown.map((i) => <li key={i} className="t-meta border-l-2 pl-2 text-ink" style={{ borderColor: "var(--match)" }}>{requirements[i]}</li>)}
        </ul>
      )}
      {hit.length > 3 && (
        <button type="button" className="linkbtn t-meta self-start" aria-expanded={all} onClick={() => setAll(!all)}>
          {all ? "Show fewer" : `${hit.length - 3} more`}
        </button>
      )}
    </div>
  );
}

type SourceLine = ReturnType<typeof substitute>[number];

/**
 * The .tex pane and the paper preview, memoised down to the line and the bullet: a step move changes one
 * bullet, so only that line and that bullet re-render (lag trace: the whole pane re-rendered per step).
 */
const TexSource = memo(function TexSource({ lines, cur, onPick }: { lines: SourceLine[]; cur: string; onPick(id: string): void }) {
  return (
    <pre className="texsrc scroll t-data m-0" tabIndex={0} aria-label="CV source with changes">
      {lines.map((l) => <TexLine key={l.n} n={l.n} text={l.text} changed={!!l.changed} bullet={l.bullet} isCur={!!l.bullet && l.bullet === cur} onPick={onPick} />)}
    </pre>
  );
});

const TexLine = memo(function TexLine({ n, text, changed, bullet, isCur, onPick }: { n: number; text: string; changed: boolean; bullet?: string; isCur: boolean; onPick(id: string): void }) {
  return (
    <span className={`texline ${changed ? "is-changed" : ""} ${isCur ? "is-cur" : ""}`} onClick={() => { if (bullet) onPick(bullet); }}>
      <span className="ln" aria-hidden="true">{n}</span>{text}{"\n"}
    </span>
  );
});

const Paper = memo(function Paper({ bullets, shown }: { bullets: Bullet[]; shown: Record<string, string> }) {
  const sections = useMemo(() => [...new Set(bullets.map((b) => b.section))], [bullets]);
  return (
    <div className="paper">
      {sections.map((s) => (
        <section key={s} className="mb-3">
          <h3 className="t-label m-0 border-b pb-1" style={{ borderColor: "var(--line-soft)" }}>{s}</h3>
          <ul className="m-0 mt-1 pl-5">
            {bullets.filter((b) => b.section === s).map((b) => <PaperBullet key={b.id} text={shown[b.id] ?? b.text} changed={!!shown[b.id]} />)}
          </ul>
        </section>
      ))}
    </div>
  );
});

const PaperBullet = memo(function PaperBullet({ text, changed }: { text: string; changed: boolean }) {
  // A changed bullet carries a bar at its left edge as well as the tint, so the paper shows what moved at a glance.
  return <li className={`t-meta text-ink ${changed ? "is-changed" : ""}`} style={changed ? { boxShadow: "inset 3px 0 0 var(--match)", paddingLeft: 6 } : undefined}><ChangedText text={text} /></li>;
});

// Memoised: a step move re-rendered and re-diffed every bullet's text in the overview and the paper, though
// only the current bullet's text changes (lag trace).
const ChangedText = memo(function ChangedText({ text }: { text: string }) {
  const seen = useRef<{ text: string; before?: string }>({ text });
  if (seen.current.text !== text) seen.current = { text, before: seen.current.text };
  return <DiffText text={text} prev={seen.current.before} />;
});

/** A failed PDF in plain words (e2e-live P0 #1 showed the raw "tailor: invalid cv:"); the choices stay put. */
export function renderWhy(msg: string): string {
  const reason = msg.replace(/^tailor:\s*/i, "").replace(/^invalid cv:\s*/i, "").trim();
  const head = "Couldn't make the PDF";
  if (isNetworkError(reason)) return `${head}: couldn't reach Wavelength. Check your connection, then press Render PDF again; your choices are kept.`;
  if (/not found|404/i.test(reason)) return `${head}: this tailoring is gone. Open Tailor CV again to rewrite it.`;
  if (/unavailable|503|502|timeout/i.test(reason)) return `${head}: the PDF service is busy. Try again in a minute; your choices are kept.`;
  return reason ? `${head} (${reason}). Try again; your choices are kept.` : `${head}. Try again; your choices are kept.`;
}
