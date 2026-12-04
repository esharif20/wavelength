import { memo, startTransition, useEffect, useMemo, useRef, useState } from "react";
import { isNetworkError } from "../editor/client";
import { Help } from "../bits/Help";
import { PullBar } from "../bits/PullBar";
import type { Bullet, RenderResult, TailoredBullet, Tailoring } from "../../lib/jobtypes";
import { bulletsAsTex, substitute } from "../../lib/tex";
import { Working } from "../bits";
import { Download } from "../shell/Icons";
import { SampleNote } from "../shell/Panel";
import { wordDiff } from "./BulletDiff";
import { sounds, xOf } from "../../lib/sound/sounds";
import { useJobs } from "./JobRadar";
import { altsFor, cycleAlt, refusedWhy, rungAt, shownRung, type Alts } from "../../lib/spider";
import { coverage, loadChoices, matchOf, paperOf, pullOf, saveChoices, textOf, toScore, type Choice } from "../../lib/tailorv2";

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
 * Tailor v3: the CV is the stage. The paper is an HTML render of the CV; a tailored bullet swaps on it the moment
 * Me ↔ Job or its own bar moves, with the job's words lit, so cause and effect sit in one place. Each bullet's
 * controls sit on the same grid row as the bullet (no measuring), and hovering either lights both. One line says
 * what is happening. Nothing here calls a model: the ladder was written and checked before the editor opened.
 * The PDF is export only. Choices are kept per job.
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
  // The requirement whose meter was pressed: its bullets are lit.
  const [lit, setLit] = useState<number | null>(null);
  const [fold, setFold] = useState<{ how: boolean; reqs: boolean; tex: boolean }>({ how: false, reqs: false, tex: false });
  const [applied, setApplied] = useState<{ busy: boolean; done: boolean; err?: string }>({ busy: false, done: false });
  const [render, setRender] = useState<{ busy: boolean; out?: RenderResult; err?: string }>({ busy: false });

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
  // The .tex and the PDF carry accepted steps only; the paper shows what each row shows now.
  const chosen = useMemo(() => Object.fromEntries(Object.entries(choice).filter((e): e is [string, number] => typeof e[1] === "number")), [choice]);
  const shownTex = useMemo(() => Object.fromEntries(tb.filter((b) => typeof choice[b.bullet_id] === "number").map((b) => [b.bullet_id, rungAt(b, choice[b.bullet_id] as number, alts).text])), [tb, choice, alts]);
  const cov = useMemo(() => (ready ? coverage(t!, chosen, alts) : null), [ready, t, chosen, alts]);
  const preview = useMemo(() => (ready ? coverage(t!, Object.fromEntries(rows.map((r) => [r.b.bullet_id, r.rung])), alts) : null), [ready, t, rows, alts]);
  const source = useMemo(() => (tex && fold.tex ? substitute(tex, Object.fromEntries(tb.map((b) => [b.bullet_id, b.original])), shownTex) : []), [tex, fold.tex, tb, shownTex]);
  const paper = useMemo(() => paperOf(bullets, t?.bullets ?? []), [bullets, t]);

  if (err) return <p role="alert" className="t-body m-0 p-4 text-fault">{err}</p>;
  if (!t || t.status === "pending") return <Pending t={t} root={root} paper={paper} />;
  if (t.status === "failed") return <p role="alert" className="t-body m-0 p-4">{failedWhy(t.reason)} Your CV stays as it is.</p>;
  if (tb.length === 0) return <p className="t-body m-0 p-4">No tailored bullets this time: none of your bullets matched this job's requirements. Your CV stays as it is.</p>;

  const reqs = t.requirements?.length ? t.requirements : requirements;
  const doRender = async () => {
    setRender({ busy: true });
    try { setRender({ busy: false, out: await api.render(eventId, chosen, altsFor(chosen, alts)) }); }
    catch (e) { setRender({ busy: false, err: renderWhy(e instanceof Error ? e.message : "") }); }
  };
  const markApplied = async () => {
    setApplied({ busy: true, done: false });
    try { await api.setApplication(eventId, { state: "applied" }); setApplied({ busy: false, done: true }); onApplied?.(); }
    catch (e) { setApplied({ busy: false, done: false, err: e instanceof Error && isNetworkError(e.message) ? "Not marked: couldn't reach Wavelength. Check your connection and press Mark applied again." : e instanceof Error ? e.message : "That didn't save." }); }
  };
  const texOut = tex ? substitute(tex, Object.fromEntries(tb.map((b) => [b.bullet_id, b.original])), shownTex).map((l) => l.text).join("\n") : "";
  const before = matchOf(cov!.before), could = matchOf(preview!.now);
  const accepted = rows.filter((r) => typeof r.c === "number").length;
  const leaning = rows.filter((r) => r.c !== null && r.rung > 0).length;
  const passing = rows.filter((r) => r.c === undefined && r.rung > 0);
  const byId = new Map(rows.map((r, i) => [r.b.bullet_id, { r, i }]));
  const step = (b: TailoredBullet, n: number) => {
    const s = b.ladder[n];
    if (s && (!s.guard.ok || !s.guard.claim_ok)) sounds.rejected(xOf(root.current)); else sounds.step(n, 4, xOf(root.current));
  };
  const toggle = (k: keyof typeof fold) => setFold((f) => ({ ...f, [k]: !f[k] }));

  return (
    <div className="tailor tv3" ref={root}>
      <header className="tv3-head">
        <p className="tv3-now m-0" role="status" aria-label={`Match ${before} to ${could} out of 100`}>
          {justReady && <span className="land">Ready. </span>}
          Leaning {leaning} bullet{leaning === 1 ? "" : "s"} toward this job · {accepted} accepted · match {before === could ? before : <>{before} <span aria-hidden="true">→</span> {could}</>}
        </p>
        <PullBar label="Me ↔ Job" origin="start" ends={["Me", "Job"]} stops={STOPS} requested={at / 4}
          title="Slide toward Job: every undecided bullet on the paper moves closer to the job's words. Nothing is sent."
          valueText={(v) => STEP_NAMES[Math.round(v * 4)]!}
          // A transition: every bullet re-diffs on a new step, so the bar's thumb (moved outside React) stays at 60 FPS
          // while the paper follows in interruptible slices.
          onMove={(v) => startTransition(() => setAt(Math.round(v * 4)))} onCommit={(v) => setAt(Math.round(v * 4))} />
        <div className="tv3-acts">
          <button type="button" className="btn primary t-tab" disabled={!passing.length}
            onClick={() => setChoice({ ...choice, ...Object.fromEntries(passing.map((r) => [r.b.bullet_id, r.rung])) })}>Accept all shown ({passing.length})</button>
          <button type="button" className="btn ghost t-tab" disabled={!accepted && rows.every((r) => r.c === undefined) && !Object.keys(pos).length && !at}
            onClick={() => { setChoice({}); setPos({}); setAt(0); }}>Reset</button>
          <button type="button" className="linkbtn t-meta" aria-expanded={fold.how} onClick={() => toggle("how")}>How it works</button>
          {reqs.length > 0 && <button type="button" className="linkbtn t-meta tv3-reqs-toggle" aria-expanded={fold.reqs} onClick={() => toggle("reqs")}>What the job asks for ({reqs.length})</button>}
        </div>
        <div className="expand tv3-how" data-open={fold.how}>
          <div>
            <p className="t-meta m-0">Your CV, pulled toward {title}. Each tailored bullet has five versions, from your wording to the job's; every one was checked against your CV, so nothing is invented. A version that would add a claim is skipped and the nearest safe one shows.</p>
            <p className="t-meta m-0">Match is how well your CV covers the job's requirements, 0 to 100: for each requirement, the closest line of your CV (0 is about something else, 100 says the same thing), averaged. The first number is your CV as written; the second, the paper as it reads now.</p>
            <p className="t-meta m-0">The paper changes as you steer; the .tex and the PDF carry only what you accept.</p>
          </div>
        </div>
      </header>

      <div className="tv3-stage" data-reqs={fold.reqs ? "open" : undefined}>
        <section className="tv3-sheet" aria-label="Your CV, as it reads now">
          {paper.map((sec, si) => (
            <div key={sec.name} className="tv3-sec" style={{ display: "contents" }}>
              <h3 className="tv3-cell tv3-h" data-first={si === 0 ? "" : undefined}>{sec.name}</h3>
              <span className="tv3-gut" aria-hidden="true" />
              {sec.items.map((p, k) => {
                const hit = byId.get(p.id);
                const last = si === paper.length - 1 && k === sec.items.length - 1 ? "" : undefined;
                if (!hit) return (
                  <div key={p.id} className="tv3-line" style={{ display: "contents" }}>
                    <p className="tv3-cell tv3-b" data-last={last}>{p.text}</p>
                    <span className="tv3-gut" aria-hidden="true" />
                  </div>
                );
                const { r: { b, c, want, rung, text, refused, pull }, i } = hit;
                const s = rungAt(b, rung, alts);
                const nAlts = b.ladder[rung]?.alternatives?.length ?? 0;
                const on = lit !== null && (s.addresses ?? []).includes(lit);
                const state = c === undefined ? (rung > 0 ? "leaning" : "open") : c === null ? "kept" : "accepted";
                return (
                  <div key={p.id} role="group" aria-label={`Bullet ${i + 1}`} className="tv3-line" data-state={state} data-lit={on ? "" : undefined} style={{ display: "contents" }}>
                    <p className="tv3-cell tv3-b" data-last={last} data-state={state} data-lit={on ? "" : undefined} title={text !== b.original ? `Your wording: ${b.original}` : undefined}>
                      <PaperText from={b.original} to={text} />
                    </p>
                    <div className="tv3-ctl" data-state={state} data-lit={on ? "" : undefined}>
                      <div className="tv3-ctl-row">
                        <PullBar label={`Bullet ${i + 1}`} origin="start" stops={STOPS} requested={want / 4} measured={pull.now / 100}
                          delta={(pull.now - pull.before) / 100} deadBand={0.005} fmt={points} disabled={c !== undefined}
                          valueText={(v) => `${STEP_NAMES[Math.round(v * 4)]}; pull toward the job ${pull.now} of 100`}
                          onMove={(v) => { startTransition(() => setPos((q) => ({ ...q, [b.bullet_id]: Math.round(v * 4) }))); step(b, Math.round(v * 4)); }}
                          onCommit={(v) => setPos((q) => ({ ...q, [b.bullet_id]: Math.round(v * 4) }))} />
                        {c === undefined ? (
                          <span className="tv3-ctl-acts">
                            <button type="button" className="btn t-tab" disabled={rung === 0} onClick={() => setChoice({ ...choice, [b.bullet_id]: rung })}
                              aria-label={`Accept bullet ${i + 1}`}>Accept</button>
                            <button type="button" className="btn ghost t-tab" onClick={() => setChoice({ ...choice, [b.bullet_id]: null })}
                              aria-label={`Reject bullet ${i + 1}, keep your wording`}>Reject</button>
                          </span>
                        ) : (
                          <span className="tv3-ctl-acts">
                            <span className={`pill t-meta ${c === null ? "" : "match"}`}>{c === null ? "Yours kept" : "Accepted"}</span>
                            <button type="button" className="linkbtn t-meta" onClick={() => { const n = { ...choice }; delete n[b.bullet_id]; setChoice(n); }}
                              aria-label={`Undo bullet ${i + 1}`}>Undo</button>
                          </span>
                        )}
                      </div>
                      {refused && (
                        <p className="tv3-ghost t-meta m-0" role="status" title={`Closer version not used: ${refusedWhy(refused.guard)}.`}>Closer version not used: {refusedWhy(refused.guard)}. {rung === 0 ? "Showing your wording." : "Showing the nearest safe one."}</p>
                      )}
                      {nAlts > 1 && c === undefined && (
                        <button type="button" className="linkbtn t-meta tv3-alt" onClick={() => setAlts(cycleAlt(b, rung, alts, 1))}>
                          Another wording ({(alts[`${b.bullet_id}:${rung}`] ?? 0) + 1} of {nAlts})</button>
                      )}
                    </div>
                  </div>
                );
              })}
            </div>
          ))}
        </section>

        {reqs.length > 0 && (
          <aside className="tv3-meters" aria-label="What the job asks for">
            <h3 className="t-label m-0">What the job asks for <Help label="the requirement meters">Each bar is one of the job's requirements: the tick is your CV as written, the fill is the paper as it reads now (0 is unrelated, 100 says the same thing). Press one to light the bullets that speak to it.</Help></h3>
            <ul className="m-0 list-none p-0">
              {reqs.map((r, k) => {
                const b0 = toScore(cov!.before[k] ?? 0), n0 = toScore(preview!.now[k] ?? 0);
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

      <footer className="tv3-foot">
        {render.out && (
          <span className="t-meta" role="status" aria-label="Render result">
            {render.out.pages} page{render.out.pages === 1 ? "" : "s"}{render.out.overflow_lines > 0 ? `, ${render.out.overflow_lines} line${render.out.overflow_lines === 1 ? "" : "s"} over` : ", fits"}
          </span>
        )}
        {render.err && <span role="alert" className="t-meta text-fault">{render.err}</span>}
        {sample && render.out && <SampleNote>No PDF in the sample</SampleNote>}
        {applied.err && <span role="alert" className="t-meta text-fault">{applied.err}</span>}
        <span className="ml-auto" />
        <button type="button" className="btn ghost t-tab" aria-expanded={fold.tex} onClick={() => toggle("tex")}>{fold.tex ? "Hide .tex" : "Show .tex"}</button>
        <a className="btn ghost t-tab no-underline" download="cv-tailored.tex" href={`data:text/x-tex;charset=utf-8,${encodeURIComponent(texOut)}`}><Download />Download .tex</a>
        {render.out?.pdf_url
          ? <a className="btn t-tab no-underline" href={render.out.pdf_url} download target="_blank" rel="noreferrer"><Download />Download PDF</a>
          : <button type="button" className="btn t-tab" onClick={() => void doRender()} disabled={render.busy}>{render.busy ? "Making the PDF…" : "Export PDF"}</button>}
        {applied.done ? <span className="pill match t-label">Applied</span>
          : <button type="button" className="btn primary t-tab" onClick={() => void markApplied()} disabled={applied.busy}>{applied.busy ? "Saving…" : "Mark applied"}</button>}
      </footer>
      {fold.tex && (
        <section aria-label="CV source" className="tailor-pane tv3-tex">
          <h3 className="t-label m-0 px-3 py-2">{partial ? "Your bullet lines (.tex)" : "cv.tex"} <span className="t-meta normal-case">· read only, accepted bullets only</span></h3>
          <TexSource lines={source} />
        </section>
      )}
    </div>
  );
}

/**
 * While the ladder is written: the same paper, the bullets as written, and beside each one being tailored its
 * state, filling as each batch lands. One line says the stage.
 */
function Pending({ t, root, paper }: { t: Tailoring | null; root: React.RefObject<HTMLDivElement | null>; paper: ReturnType<typeof paperOf> }) {
  const p = t?.progress;
  const rows = t?.bullets ?? [];
  const written = new Set(p?.written ?? []);
  const idx = new Map(rows.map((b, i) => [b.bullet_id, i]));
  const line = !p ? "Choosing which bullets to rewrite" : p.stage === "writing" ? `Writing ${p.total} bullets · ${p.done} written`
    : p.stage === "checking" ? `Checking every version against your CV · ${p.total} bullets` : `Measuring lines on the page · ${p.total} bullets`;
  const frac = p ? (p.stage === "writing" ? (p.done / Math.max(1, p.total)) * 0.7 : p.stage === "checking" ? 0.8 : 0.92) : 0.05;
  return (
    <div className="tailor tv3" ref={root}>
      <header className="tv3-head">
        <Working status="working" label={line} />
        <div className="tv3-progress" role="progressbar" aria-label="Tailoring progress" aria-valuemin={0} aria-valuemax={100} aria-valuenow={Math.round(frac * 100)}>
          <span style={{ transform: `scaleX(${frac})` }} />
        </div>
        <p className="t-meta m-0">Five versions of each bullet, from your wording to the job's. The controls fill in beside the paper as they are written.</p>
      </header>
      {paper.length > 0 && (
        <div className="tv3-stage">
          <section className="tv3-sheet" aria-label="Your CV, as it reads now">
            {paper.map((sec, si) => (
              <div key={sec.name} style={{ display: "contents" }}>
                <h3 className="tv3-cell tv3-h" data-first={si === 0 ? "" : undefined}>{sec.name}</h3>
                <span className="tv3-gut" aria-hidden="true" />
                {sec.items.map((b, k) => {
                  const i = idx.get(b.id);
                  const last = si === paper.length - 1 && k === sec.items.length - 1 ? "" : undefined;
                  const done = i !== undefined && (written.has(b.id) || (p && p.stage !== "writing"));
                  return (
                    <div key={b.id} role={i === undefined ? undefined : "group"} aria-label={i === undefined ? undefined : `Bullet ${i + 1}`} style={{ display: "contents" }}>
                      <p className="tv3-cell tv3-b" data-last={last} data-state={i === undefined ? undefined : done ? "written" : "writing"}>{b.text}</p>
                      {i === undefined ? <span className="tv3-gut" aria-hidden="true" /> : (
                        <div className="tv3-ctl" data-state={done ? "written" : "writing"}>
                          <span className="t-meta">{done ? (p?.stage === "writing" ? "written · checking next" : "written") : "writing…"}</span>
                        </div>
                      )}
                    </div>
                  );
                })}
              </div>
            ))}
          </section>
        </div>
      )}
    </div>
  );
}

type SourceLine = ReturnType<typeof substitute>[number];

/** The .tex fold, memoised down to the line: accepting one bullet changes one line. */
const TexSource = memo(function TexSource({ lines }: { lines: SourceLine[] }) {
  return (
    <pre className="texsrc scroll t-data m-0" tabIndex={0} aria-label="CV source with changes">
      {lines.map((l) => <TexLine key={l.n} n={l.n} text={l.text} changed={!!l.changed} />)}
    </pre>
  );
});

const TexLine = memo(function TexLine({ n, text, changed }: { n: number; text: string; changed: boolean }) {
  return <span className={`texline ${changed ? "is-changed" : ""}`}><span className="ln" aria-hidden="true">{n}</span>{text}{"\n"}</span>;
});

/**
 * A bullet as it prints, the words that came from the job lit. The paper reads as the CV would, so removed words
 * are not shown (the row's title carries the original). Memoised on the pair: a step move re-diffs only the
 * bullets whose text changed.
 */
const PaperText = memo(function PaperText({ from, to }: { from: string; to: string }) {
  if (from === to) return <>{to}</>;
  const pieces = wordDiff(from, to).filter((x) => x.kind !== "del");
  return (
    <>
      <span aria-hidden="true">
        {pieces.map((x, k) => <span key={k}>{k > 0 && " "}{x.kind === "ins" ? <mark className="tv3-ins">{x.text}</mark> : x.text}</span>)}
      </span>
      <span className="sr-only">{to}</span>
    </>
  );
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
