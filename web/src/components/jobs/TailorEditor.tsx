import { memo, startTransition, useEffect, useMemo, useRef, useState } from "react";
import { PdfSheet } from "./ProfileView";
import { PdfView } from "../editor/PdfView";
import { isNetworkError } from "../editor/client";
import { Help } from "../bits/Help";
import { PullBar } from "../bits/PullBar";
import type { Bullet, RenderResult, TailoredBullet, Tailoring } from "../../lib/jobtypes";
import { bulletsAsTex, substitute } from "../../lib/tex";
import { Working } from "../bits";
import { Download } from "../shell/Icons";
import { SampleNote, Tabs, tabPanelProps } from "../shell/Panel";
import { BulletDiff } from "./BulletDiff";
import { DiffText } from "../stream";
import { sounds, xOf } from "../../lib/sound/sounds";
import { useJobs } from "./JobRadar";
import { altsFor, cycleAlt, refusedWhy, rungAt, shownRung, type Alts } from "../../lib/spider";
import { coverage, loadChoices, matchOf, pullOf, saveChoices, textOf, toScore, type Choice } from "../../lib/tailorv2";

const STOPS = [0, 0.25, 0.5, 0.75, 1];
const STEP_NAMES = ["your wording", "mostly you", "halfway", "mostly the job", "closest to the job"];
const points = (v: number) => `${v > 0 ? "+" : v < 0 ? "−" : "±"}${Math.round(Math.abs(v) * 100)}`;

/** A failed tailoring's reason (tailor service `fail(...)`) in plain words. */
export function failedWhy(reason?: string): string {
  if (reason === "budget") return "Today's AI budget is used up; it resets at midnight UTC.";
  if (reason === "job_missing") return "The job ad is no longer stored, so there was nothing to tailor to.";
  if (reason === "cv_missing") return "Your CV file is missing; upload it again on the Profile page.";
  if (reason === "bad_input") return "The job ad or your CV file couldn't be read.";
  if (reason?.startsWith("latex")) return "Your CV didn't compile, so no bullets were rewritten.";
  return "Tailoring failed after several tries.";
}

/**
 * Tailor v2: see the CV move toward the job. One page: the match before and with what is accepted, every tailored
 * bullet as a row (its pull toward the job, the change as a word diff, Accept and Reject), one Me ↔ Job bar that
 * moves every undecided row, and the job's requirements as meters that show what each change covers. Nothing here
 * calls a model: the ladder was written and checked before the editor opened. Choices are kept per job.
 */
export function TailorEditor({ eventId, title, bullets, requirements = [], onApplied }: { eventId: string; title: string; bullets: Bullet[]; requirements?: string[]; onApplied?(): void }) {
  const { api, sample } = useJobs();
  const [t, setT] = useState<Tailoring | null>(null);
  const [err, setErr] = useState<string | null>(null);
  const [tex, setTex] = useState<string | null>(null);
  // True when GET /profile/cv failed and the source view is rebuilt from the parsed bullets.
  const [partial, setPartial] = useState(false);
  const saved = useMemo(() => loadChoices(eventId), [eventId]);
  const [choice, setChoice] = useState<Record<string, Choice>>(saved?.choice ?? {});
  // Me ↔ Job for every undecided row (a ladder step, 0 to 4), and a row's own step where it was moved by itself.
  const [at, setAt] = useState(saved?.at ?? 0);
  const [pos, setPos] = useState<Record<string, number>>(saved?.pos ?? {});
  const [alts, setAlts] = useState<Alts>(saved?.alts ?? {});
  useEffect(() => saveChoices(eventId, { choice, at, pos, alts }), [eventId, choice, at, pos, alts]);
  // The requirement whose meter was pressed: its rows are lit.
  const [lit, setLit] = useState<number | null>(null);
  const [view, setView] = useState<"page" | "pdf">("pdf");
  const [showTex, setShowTex] = useState(false);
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
  // Set when this editor watched the ladder go from pending to ready: the ready cue plays once.
  const [justReady, setJustReady] = useState(false);
  const waited = useRef(false);
  // The ladder is written in the background after Shortlist; poll until it is ready (each poll fills more rows).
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

  const ready = t?.status === "ready" && (t.bullets?.length ?? 0) > 0;
  const tb = useMemo(() => (ready ? t!.bullets : []), [ready, t]);
  // What each row shows: an accepted step, the original, or (undecided) its own step or the Me ↔ Job step.
  const rows = useMemo(() => tb.map((b) => {
    const c = choice[b.bullet_id];
    const want = c === null ? 0 : typeof c === "number" ? c : pos[b.bullet_id] ?? at;
    const { rung, text } = textOf(b, c, want, alts);
    const refused = c === undefined || typeof c === "number" ? shownRung(b, want).refused : null;
    return { b, c, want, rung, text, refused, pull: pullOf(b, rung, alts) };
  }), [tb, choice, pos, at, alts]);
  // The page and the PDF carry accepted steps only; the ring shows them against the CV as written, and what the
  // rows now show if every one were accepted.
  const chosen = useMemo(() => Object.fromEntries(Object.entries(choice).filter((e): e is [string, number] => typeof e[1] === "number")), [choice]);
  const shownPage = useMemo(() => Object.fromEntries(tb.filter((b) => typeof choice[b.bullet_id] === "number").map((b) => [b.bullet_id, rungAt(b, choice[b.bullet_id] as number, alts).text])), [tb, choice, alts]);
  const cov = useMemo(() => (ready ? coverage(t!, chosen, alts) : null), [ready, t, chosen, alts]);
  const preview = useMemo(() => (ready ? coverage(t!, Object.fromEntries(rows.map((r) => [r.b.bullet_id, r.rung])), alts) : null), [ready, t, rows, alts]);
  const source = useMemo(() => (tex ? substitute(tex, Object.fromEntries(tb.map((b) => [b.bullet_id, b.original])), shownPage) : []), [tex, tb, shownPage]);

  // The centre is the compiled CV: render once the ladder is ready, then again a second after each accepted step.
  // (The sample has no latex service, so it only renders on the button.)
  const renderRef = useRef<() => void>(() => {});
  const chosenKey = JSON.stringify([chosen, alts]);
  const auto = useRef(0);
  useEffect(() => {
    if (!ready || sample) return;
    window.clearTimeout(auto.current);
    auto.current = window.setTimeout(() => renderRef.current(), 1000);
    return () => window.clearTimeout(auto.current);
  }, [ready, chosenKey, sample]);

  if (err) return <p role="alert" className="t-body m-0 p-4 text-fault">{err}</p>;
  if (!t || t.status === "pending") return <Pending t={t} root={root} />;
  if (t.status === "failed") return <p role="alert" className="t-body m-0 p-4">{failedWhy(t.reason)} Your CV stays as it is.</p>;
  if (tb.length === 0) return <p className="t-body m-0 p-4">No tailored bullets this time: none of your bullets matched this job's requirements. Your CV stays as it is.</p>;

  const reqs = t.requirements?.length ? t.requirements : requirements;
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
  const before = matchOf(cov!.before), now = matchOf(cov!.now), could = matchOf(preview!.now);
  const decided = rows.filter((r) => r.c !== undefined).length;
  const passing = rows.filter((r) => r.c === undefined && r.rung > 0);
  const step = (b: TailoredBullet, n: number) => {
    const s = b.ladder[n];
    if (s && (!s.guard.ok || !s.guard.claim_ok)) sounds.rejected(xOf(root.current)); else sounds.step(n, 4, xOf(root.current));
  };

  return (
    <div className="tailor tv2" ref={root}>
      <header className="tv2-head">
        <MatchRing before={before} now={now} />
        <div className="tv2-intro">
          <p className="t-body m-0 text-ink-strong">Your CV, pulled toward {title}. Nothing invented: every version was checked against your CV.</p>
          {justReady && <p className="t-meta stream m-0" role="status"><span className="land">Ready: {tb.length} bullets, five versions each.</span></p>}
          <p className="t-meta m-0">{decided} of {tb.length} decided{could !== now ? ` · accepting what is shown makes it ${could}` : ""}</p>
          <PullBar label="Me ↔ Job" origin="start" ends={["Me", "Job"]} stops={STOPS} requested={at / 4}
            title="Slide toward Job to show versions closer to the job's words. Nothing is sent; rows you moved or decided stay put."
            valueText={(v) => `Step ${Math.round(v * 4) + 1} of 5, ${STEP_NAMES[Math.round(v * 4)]}`}
            // A transition: every row re-diffs on a new step, so the bar's thumb (moved outside React) stays at 60 FPS
            // while the rows follow in interruptible slices (the old dial's lag trace, same fix).
            onMove={(v) => startTransition(() => setAt(Math.round(v * 4)))} onCommit={(v) => setAt(Math.round(v * 4))} />
        </div>
        <div className="tv2-acts">
          <button type="button" className="btn primary t-tab" disabled={!passing.length}
            onClick={() => setChoice({ ...choice, ...Object.fromEntries(passing.map((r) => [r.b.bullet_id, r.rung])) })}>Accept all shown ({passing.length})</button>
          <button type="button" className="btn ghost t-tab" disabled={!decided && !Object.keys(pos).length && !at}
            onClick={() => { setChoice({}); setPos({}); setAt(0); }}>Reset</button>
        </div>
      </header>

      <div className="tv2-body">
        <ol className="tv2-rows" aria-label="Your bullets">
          {rows.map(({ b, c, want, rung, refused, pull }, i) => {
            const s = rungAt(b, rung, alts);
            const nAlts = b.ladder[rung]?.alternatives?.length ?? 0;
            const on = lit !== null && (s.addresses ?? []).includes(lit);
            return (
              <li key={b.bullet_id} className="tv2-row" data-lit={on ? "" : undefined} data-state={c === undefined ? "open" : c === null ? "kept" : "accepted"}>
                <PullBar label={`Bullet ${i + 1}`} origin="start" stops={STOPS} requested={want / 4} measured={pull.now / 100}
                  delta={(pull.now - pull.before) / 100} deadBand={0.005} fmt={points} disabled={c !== undefined}
                  valueText={(v) => `Step ${Math.round(v * 4) + 1} of 5; pull toward the job ${pull.now} of 100`}
                  onMove={(v) => { startTransition(() => setPos((p) => ({ ...p, [b.bullet_id]: Math.round(v * 4) }))); step(b, Math.round(v * 4)); }}
                  onCommit={(v) => setPos((p) => ({ ...p, [b.bullet_id]: Math.round(v * 4) }))} />
                <p className="t-body m-0 text-ink-strong tv2-text" aria-live="polite"><BulletDiff from={b.original} to={s.text} /></p>
                {refused && (
                  <p className="tv2-ghost t-meta m-0" role="status">Step {want + 1} not used: {refusedWhy(refused.guard)}. {rung === 0 ? "Showing your wording." : `Showing step ${rung + 1}.`}</p>
                )}
                <div className="tv2-row-acts">
                  {c === undefined ? (
                    <>
                      <button type="button" className="btn t-tab" disabled={rung === 0} onClick={() => setChoice({ ...choice, [b.bullet_id]: rung })}
                        aria-label={`Accept bullet ${i + 1}`}>Accept</button>
                      <button type="button" className="btn ghost t-tab" onClick={() => setChoice({ ...choice, [b.bullet_id]: null })}
                        aria-label={`Reject bullet ${i + 1}, keep your wording`}>Reject</button>
                    </>
                  ) : (
                    <>
                      <span className={`pill t-meta ${c === null ? "" : "match"}`}>{c === null ? "Your wording kept" : `Accepted, step ${c + 1}`}</span>
                      <button type="button" className="linkbtn t-meta" onClick={() => { const n = { ...choice }; delete n[b.bullet_id]; setChoice(n); }}
                        aria-label={`Undo bullet ${i + 1}`}>Undo</button>
                    </>
                  )}
                  {nAlts > 1 && c === undefined && (
                    <button type="button" className="linkbtn t-meta" onClick={() => setAlts(cycleAlt(b, rung, alts, 1))}>
                      Another wording ({(alts[`${b.bullet_id}:${rung}`] ?? 0) + 1} of {nAlts})</button>
                  )}
                </div>
              </li>
            );
          })}
        </ol>
        {reqs.length > 0 && (
          <aside className="tv2-meters" aria-label="What the job asks for">
            <h3 className="t-label m-0">What the job asks for <Help label="the requirement meters">Each bar is one of the job's requirements: grey is how well your CV as written covers it, the fill is with what you accepted (0 is unrelated, 100 says the same thing). Press one to light the bullets that speak to it.</Help></h3>
            <ul className="m-0 list-none p-0">
              {reqs.map((r, k) => {
                const b0 = toScore(cov!.before[k] ?? 0), n0 = toScore(cov!.now[k] ?? 0);
                return (
                  <li key={k}>
                    <button type="button" className="tv2-meter" aria-pressed={lit === k} title={r}
                      aria-label={`${r}: ${b0} before, ${n0} now`} onClick={() => setLit(lit === k ? null : k)}>
                      <span className="tv2-meter-label">{r}</span>
                      <span className="tv2-meter-track" aria-hidden="true">
                        <span className="tv2-meter-now" style={{ transform: `scaleX(${n0 / 100})` }} />
                        <span className="tv2-meter-before" style={{ left: `${b0}%` }} />
                      </span>
                      <span className="tv2-meter-num t-data">{n0 > b0 ? `${b0}→${n0}` : n0}</span>
                    </button>
                  </li>
                );
              })}
            </ul>
          </aside>
        )}
      </div>

      <div className={`tailor-split ${showTex ? "" : "one"}`}>
        {showTex && <section aria-label="CV source" className="tailor-pane">
          <h3 className="t-label m-0 px-3 py-2">{partial ? "Your bullet lines (.tex)" : "cv.tex"} <span className="t-meta normal-case">· read only</span></h3>
          <TexSource lines={source} cur="" onPick={() => {}} />
        </section>}
        <section aria-label="Preview" className="tailor-pane pane-preview">
          <div className="flex flex-wrap items-center gap-2 px-3 py-2">
            <Tabs<"page" | "pdf"> idPrefix="pv" label="Preview" value={view} onChange={setView}
              tabs={[{ id: "pdf", label: "PDF", disabled: !render.out?.pdf_url }, { id: "page", label: "Text" }]} />
            <span className="ml-auto" />
            <button type="button" className="btn ghost t-tab" aria-pressed={showTex} onClick={() => setShowTex((v) => !v)}>{showTex ? "Hide .tex" : "Show .tex"}</button>
            <button type="button" className="btn primary t-tab" onClick={() => void doRender()} disabled={render.busy} aria-label="Render PDF">{render.busy ? "Rendering…" : "Render PDF"}</button>
          </div>
          <div {...tabPanelProps("pv", view)} className="scroll min-h-0 flex-1 px-3 pb-3">
            {view === "pdf" && render.out?.pdf_url ? (
              paper
                ? <div className="grid h-full min-h-[480px]"><PdfView pdf={paper} label={`Tailored CV for ${title}, as it prints`} /></div>
                : <PdfSheet title={`Tailored CV for ${title}`} url={render.out.pdf_url} pages={render.out.pages} />
            ) : (
              <Paper bullets={bullets} shown={shownPage} />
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
            {applied.done ? <span className="pill match t-eyebrow">Applied</span>
              : <button type="button" className="btn t-tab" onClick={() => void markApplied()} disabled={applied.busy}>{applied.busy ? "Saving…" : "Mark applied"}</button>}
            <a className="btn ghost t-tab no-underline" download="cv-tailored.tex" href={`data:text/x-tex;charset=utf-8,${encodeURIComponent(texOut)}`}><Download />Download .tex</a>
            {render.out?.pdf_url && <a className="btn t-tab no-underline" href={render.out.pdf_url} download target="_blank" rel="noreferrer"><Download />Download PDF</a>}
          </div>
        </section>
      </div>
    </div>
  );
}

/** The match on one 0 to 100 scale: a ring for now, a tick where the CV as written stands. */
function MatchRing({ before, now }: { before: number; now: number }) {
  const r = 30, c = 2 * Math.PI * r;
  return (
    <figure className="tv2-ring m-0" aria-label={`Match ${before} to ${now} out of 100`}>
      <svg viewBox="0 0 72 72" width="72" height="72" aria-hidden="true">
        <circle cx="36" cy="36" r={r} className="tv2-ring-track" />
        <circle cx="36" cy="36" r={r} className="tv2-ring-now" strokeDasharray={`${(c * now) / 100} ${c}`} transform="rotate(-90 36 36)" />
        <circle cx="36" cy="36" r={r} className="tv2-ring-before" strokeDasharray={`1.5 ${c}`} strokeDashoffset={-(c * before) / 100 + 0.75} transform="rotate(-90 36 36)" />
      </svg>
      <figcaption>
        <span className="t-eyebrow">Match</span>
        <span className="tv2-ring-num">{before === now ? now : <>{before} <span aria-hidden="true">→</span> {now}</>}</span>
        <Help label="the match">How well your CV covers the job's requirements, 0 to 100: for each requirement, the line of your CV closest to it (0 is about something else, 100 says the same thing), averaged. The first number is your CV as written; the second, with the versions you accepted.</Help>
      </figcaption>
    </figure>
  );
}

/** While the ladder is written: the bullets as written, filling as each batch lands, and the stage in plain words. */
function Pending({ t, root }: { t: Tailoring | null; root: React.RefObject<HTMLDivElement | null> }) {
  const p = t?.progress;
  const rows = t?.bullets ?? [];
  const written = new Set(p?.written ?? []);
  const line = !p ? "Choosing which bullets to rewrite" : p.stage === "writing" ? `Writing ${p.total} bullets · ${p.done} written`
    : p.stage === "checking" ? `Checking every version against your CV · ${p.total} bullets` : `Measuring lines on the page · ${p.total} bullets`;
  return (
    <div className="tailor tv2" ref={root}>
      <Working status="working" label={line} />
      <p className="t-meta m-0">Five versions of each bullet, from your wording to the job's. Rows fill in as they are written.</p>
      {rows.length > 0 && (
        <ol className="tv2-rows" aria-label="Your bullets">
          {rows.map((b, i) => {
            const done = written.has(b.bullet_id) || (p && p.stage !== "writing");
            return (
              <li key={b.bullet_id} className="tv2-row" data-state={done ? "written" : "writing"}>
                <span className="t-label">Bullet {i + 1}</span>
                <p className="t-body m-0 tv2-text">{b.original}</p>
                <span className="t-meta">{done ? (p?.stage === "writing" ? "written · checking next" : "written") : "writing…"}</span>
              </li>
            );
          })}
        </ol>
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
