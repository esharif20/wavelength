import { memo, useEffect, useMemo, useRef, useState } from "react";
import { isNetworkError } from "../editor/client";
import { Help } from "../bits/Help";
import type { Bullet, RenderResult, Tailoring } from "../../lib/jobtypes";
import { bulletsAsTex, substitute } from "../../lib/tex";
import { Working } from "../bits";
import { Download } from "../shell/Icons";
import { SampleNote } from "../shell/Panel";
import { BulletDiff } from "./BulletDiff";
import { sounds, xOf } from "../../lib/sound/sounds";
import { useJobs } from "./JobRadar";
import { altsFor, cycleAlt, refusedWhy, rungAt, shownRung, type Alts } from "../../lib/spider";
import { ApiRequestError } from "../../lib/api";
import { byImpact, coverage, coveredCount, draftBlocked, LIVE, loadChoices, matchOf, paperOf, REQ_BAR, saveChoices, steerChecked, steerTargets, steerWhy, backgroundOf, hasEvidence, kindOf, namesSkill, skillLabels, suggestionOf, textOf, toScore, type Choice } from "../../lib/tailorv2";
import { GapQuestion } from "../cover/GapQuestion";
import { LiveRow } from "./LiveRow";

/**
 * Tailor's sounds, at most one per 60 ms (a burst keeps the first). Each goes through cue(), so the header's sound
 * toggle gates them all; none plays on load, only from a handler.
 */
let lastSound = -Infinity;
export function tailorSound(play: (x: number) => void, el?: Element | null) {
  const now = performance.now();
  if (now - lastSound < 60) return;
  lastSound = now;
  play(xOf(el));
}
/** For tests: the next sound plays at once. */
export const resetTailorSoundGate = () => { lastSound = -Infinity; };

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
 * Tailor v4: the CV is the stage and the header says the impact: how many of the job's requirements it covers,
 * before and after. Only a bullet whose rewrite covers a requirement better gets a suggestion; it shows as a word
 * diff in place, a tag names the requirement, and Keep / Undo sit at the row's right edge. Other bullets show plain.
 * Nothing here calls a model: the ladder was written and checked before the editor opened.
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
  const [alts, setAlts] = useState<Alts>(saved?.alts ?? {});
  // Accepted live drafts' text per bullet (choice LIVE); the tailor kept the same checked text for the PDF.
  const [live, setLive] = useState<Record<string, string>>(saved?.live ?? {});
  useEffect(() => saveChoices(eventId, { choice, at: 0, pos: {}, alts, live }), [eventId, choice, alts, live]);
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
    let off = false, timer = 0, stale = 0;
    const load = () => api.tailoring(eventId).then((x) => {
      if (off) return;
      if (x.status === "pending") waited.current = true;
      else if (x.status === "ready" && waited.current) { waited.current = false; setJustReady(true); sounds.ladderReady(xOf(root.current)); }
      setT(x); setErr(null);
      // A ready tailoring with no requirements may be the stale copy a Shortlist is rebuilding right now (live
      // 2026-12-06: the editor read it once, the rebuild began a second later, and the chips never came): look again
      // for a few seconds before taking it as final.
      if (x.status === "pending" || (x.status === "ready" && !x.requirements?.length && ++stale <= 4)) timer = window.setTimeout(load, 3000);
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
  // A bullet gets a suggestion only when its rewrite covers a requirement better (lib/tailorv2 suggestionOf); the rest
  // show plain. An undecided suggestion shows its rewrite as a diff; kept shows the rewrite; dropped shows yours.
  const rows = useMemo(() => tb.map((b) => {
    const c = choice[b.bullet_id];
    const sg = suggestionOf(b, alts, t?.coverage_base);
    const want = c === null || c === LIVE ? 0 : typeof c === "number" ? c : sg?.rung ?? 0;
    const { rung, text } = textOf(b, c, want, alts, live);
    const refused = sg && c === undefined ? shownRung(b, b.ladder.length - 1).refused : null;
    return { b, c, sg, rung, text, refused };
  }), [tb, choice, alts, live, t?.coverage_base]);
  // The .tex and the PDF carry accepted steps only; the paper shows what each row shows now.
  const chosen = useMemo(() => Object.fromEntries(Object.entries(choice).filter((e): e is [string, number] => typeof e[1] === "number")), [choice]);
  const shownTex = useMemo(() => Object.fromEntries(tb.filter((b) => typeof choice[b.bullet_id] === "number").map((b) => [b.bullet_id, choice[b.bullet_id] === LIVE ? live[b.bullet_id] ?? b.original : rungAt(b, choice[b.bullet_id] as number, alts).text])), [tb, choice, alts, live]);
  const cov = useMemo(() => (ready ? coverage(t!, chosen, alts) : null), [ready, t, chosen, alts]);
  const preview = useMemo(() => (ready ? coverage(t!, Object.fromEntries(rows.map((r) => [r.b.bullet_id, r.rung])), alts) : null), [ready, t, rows, alts]);
  const source = useMemo(() => (tex && fold.tex ? substitute(tex, Object.fromEntries(tb.map((b) => [b.bullet_id, b.original])), shownTex) : []), [tex, fold.tex, tb, shownTex]);
  const paper = useMemo(() => paperOf(bullets, t?.bullets ?? []), [bullets, t]);

  // Review order: the suggestions that lift a requirement first, then by gain. It depends on the suggestions only, never
  // on what was kept, so rows do not jump under J and K. J and K move, Y keeps, N drops.
  const order = useMemo(() => rows.filter((r) => r.sg).sort((x, y) => byImpact(x.sg!, y.sg!)).map((r) => r.b.bullet_id), [rows]);
  const [cur, setCur] = useState<string | null>(null);
  // What the choices were before "Keep all", so one press puts them back.
  const [undoAll, setUndoAll] = useState<Record<string, Choice> | null>(null);
  const [skim, setSkim] = useState(false);
  // Select-to-steer: picking a requirement chip re-forms the one or two bullets with the best evidence for it, in place,
  // on the fast model. A draft shows once the local guard passes (`checking` while the claim check runs, Keep disabled)
  // and reverts with the reason if the check fails. Esc or another chip clears it.
  type Steered = { req: number; busy: boolean; draft?: string; why?: string; checking?: boolean };
  const [steered, setSteered] = useState<Record<string, Steered>>({});
  const steerSeq = useRef(0);
  // One steer in flight per bullet: the ask each bullet should show (`id:k`), and the request already running for it.
  const want = useRef<Record<string, string>>({});
  const inflight = useRef(new Map<string, { key: string; p: Promise<{ draft: string; why: string | null } | null> }>());
  // The chip whose requirement no bullet carries evidence for: it says so and asks the gap question, no model call.
  const [noEvidence, setNoEvidence] = useState<number | null>(null);
  // The one line a press ends in when no bullet could be rewritten toward it.
  const [steerNote, setSteerNote] = useState<{ k: number; why: string } | null>(null);
  // A CV bullet outside the tailoring that holds the only evidence for the pressed chip: offered in one line.
  const [offer, setOffer] = useState<{ k: number; id: string; section: string; text: string } | null>(null);
  const [adding, setAdding] = useState<string | null>(null);
  // A background chip pressed: its met / not met / unclear note (no model call).
  const [infoChip, setInfoChip] = useState<number | null>(null);
  // Cosines the tailor computed for a tailoring made before they were kept (first steer), used for ranking after.
  const [covers, setCovers] = useState<Record<string, number[]>>({});
  const learn = (r: { covers?: Record<string, number[]> }) => { if (r.covers) setCovers((c) => ({ ...c, ...r.covers })); };
  const steerCache = useRef(new Map<string, { draft: string; why: string | null }>());
  const live_ = useRef({ order, cur, steered: false });
  live_.current = { order, cur, steered: Object.keys(steered).length > 0 || steerNote !== null || offer !== null };
  useEffect(() => {
    const on = (e: KeyboardEvent) => {
      const el = e.target as HTMLElement | null;
      if (e.metaKey || e.ctrlKey || e.altKey || el?.closest("input, textarea, select, [contenteditable]")) return;
      // Esc reverts a steered draft first; with none showing it passes on (it closes the panel).
      if (e.key === "Escape") { if (live_.current.steered) { e.stopPropagation(); steerSeq.current++; want.current = {}; setSteered({}); setSteerNote(null); setOffer(null); } return; }
      const k = e.key.toLowerCase();
      const { order: o, cur: c } = live_.current;
      if (k === "j" || k === "k") {
        if (!o.length) return;
        const at = c ? o.indexOf(c) : -1;
        const next = o[k === "j" ? (at + 1) % o.length : (at <= 0 ? o.length : at) - 1]!;
        setCur(next);
        tailorSound((x) => sounds.step(1, 4, x), root.current);
        root.current?.querySelector(`[data-bid="${CSS.escape(next)}"]`)?.scrollIntoView?.({ block: "center" });
      } else if ((k === "y" || k === "n") && c && o.includes(c)) {
        const r = rows.find((x) => x.b.bullet_id === c)!;
        tailorSound(k === "y" ? sounds.accept : sounds.reject, root.current);
        setChoice((q) => ({ ...q, [c]: k === "y" ? r.rung : null }));
        setCur(o[o.indexOf(c) + 1] ?? c);
      }
    };
    window.addEventListener("keydown", on, true);
    return () => window.removeEventListener("keydown", on, true);
  }, [rows]);

  if (err) return <p role="alert" className="t-body m-0 p-4 text-fault">{err}</p>;
  if (!t || t.status === "pending") return <Pending t={t} root={root} paper={paper} />;
  if (t.status === "failed") return <p role="alert" className="t-body m-0 p-4">{failedWhy(t.reason)} Your CV stays as it is.</p>;
  if (tb.length === 0) return <p className="t-body m-0 p-4">No tailored bullets this time: none of your bullets matched this job's requirements. Your CV stays as it is.</p>;

  const reqs = t.requirements?.length ? t.requirements : requirements;
  const cvText = tex ?? bullets.map((b) => b.text).join("\n");
  const doRender = async () => {
    setRender({ busy: true });
    try {
      const out = await api.render(eventId, chosen, altsFor(chosen, alts));
      setRender({ busy: false, out });
      snd(out.overflow_lines > 0 ? sounds.limit : sounds.spawn);
    } catch (e) { setRender({ busy: false, err: renderWhy(e instanceof Error ? e.message : "") }); snd(sounds.rejected); }
  };
  const markApplied = async () => {
    setApplied({ busy: true, done: false });
    try { await api.setApplication(eventId, { state: "applied" }); setApplied({ busy: false, done: true }); snd(sounds.accept); onApplied?.(); }
    catch (e) { setApplied({ busy: false, done: false, err: e instanceof Error && isNetworkError(e.message) ? "Not marked: couldn't reach Wavelength. Check your connection and press Mark applied again." : e instanceof Error ? e.message : "That didn't save." }); }
  };
  const texOut = tex ? substitute(tex, Object.fromEntries(tb.map((b) => [b.bullet_id, b.original])), shownTex).map((l) => l.text).join("\n") : "";
  const before = matchOf(cov!.before), could = matchOf(preview!.now);
  const accepted = rows.filter((r) => typeof r.c === "number").length;
  const open = rows.filter((r) => r.sg && r.c === undefined);
  const byId = new Map(rows.map((r, i) => [r.b.bullet_id, { r, i }]));
  const nReq = reqs.length;
  const nowCovered = coveredCount(cov!.before), thenCovered = coveredCount(preview!.now);
  const snd = (play: (x: number) => void) => tailorSound(play, root.current);
  // A chip no line of the CV carries evidence for (no shared term, no named skill): marked before it is pressed and
  // listed after the chips that can be rewritten toward, so presses go where a rewrite is possible. No model call.
  const cvTexts = [...rows.map((r) => r.b.original), ...bullets.map((b) => b.text)];
  const noCv = (k: number) => {
    const r = reqs[k] ?? "";
    if (kindOf(r) === "background" || (cov!.now[k] ?? 0) >= REQ_BAR) return false;
    const skill = kindOf(r) === "skill";
    return !cvTexts.some((t) => (!skill || namesSkill(t, r)) && hasEvidence(t, r));
  };
  const chipOrder = reqs.map((_, k) => k).sort((a, b) => Number(noCv(a)) - Number(noCv(b)));
  // One outcome per press: the best bullet with evidence for requirement k (a shared term or skill) is steered; if it
  // comes back unchanged or refused, the next best is tried; at most two. The press ends in exactly one visible result,
  // the rewrite (Keep/Undo) or one line saying why not, and clears the last press's notes.
  const steerToward = (k: number) => {
    const seq = ++steerSeq.current;
    setInfoChip(null); setSteerNote(null); setNoEvidence(null);
    const skill = kindOf(reqs[k] ?? "") === "skill";
    const near = steerTargets(rows.filter((r) => r.c === undefined && (!skill || namesSkill(r.b.original, reqs[k] ?? ""))).map((r) => ({ id: r.b.bullet_id, text: r.b.original, cos: covers[r.b.bullet_id]?.[k] ?? r.b.ladder[0]?.cover?.[k] })), reqs[k] ?? "");
    want.current = {};
    setSteered({}); setOffer(null);
    const fresh = () => seq === steerSeq.current;
    if (!near.length) {
      // The whole CV, not only the tailored bullets: a bullet the tailoring left out may hold the evidence, and is
      // offered in one line; "nothing on X" is said only when no bullet anywhere carries it.
      const inside = new Set(tb.map((b) => b.bullet_id));
      const out = bullets.filter((b) => !inside.has(b.id) && (!skill || namesSkill(b.text, reqs[k] ?? "")));
      const best = steerTargets(out.map((b) => ({ id: b.id, text: b.text, cos: undefined })), reqs[k] ?? "", 1)[0];
      const pb = best ? bullets.find((b) => b.id === best) : undefined;
      if (pb) { setOffer({ k, id: pb.id, section: pb.section, text: pb.text }); snd(sounds.unlock); return; }
      const decided = tb.some((b) => choice[b.bullet_id] !== undefined && steerTargets([{ id: b.bullet_id, text: b.original, cos: undefined }], reqs[k] ?? "").length > 0);
      if (decided) { setSteerNote({ k, why: "the bullet that covers it is one you already decided on" }); snd(sounds.rejected); return; }
      setNoEvidence(k); snd(sounds.rejected); return;
    }
    snd(sounds.spawn);
    const one = (id: string): Promise<{ draft: string; why: string | null } | null> => {
      const key = `${id}:${k}`;
      const hit = steerCache.current.get(key);
      if (hit) return Promise.resolve(hit);
      // The newest press decides: a request a later press of the same chip still wants carries on.
      const current = () => want.current[id] === key;
      let run = inflight.current.get(id);
      if (run?.key !== key) {
        const p = steerChecked(api, eventId, id, k, (res) => {
          learn(res);
          if (!current()) return;
          setSteered({ [id]: { req: k, busy: false, draft: res.draft, checking: true } });
          snd(sounds.landed);
        }, current).then((res) => {
          if (!res) return null;
          learn(res);
          const v = { draft: res.draft, why: draftBlocked(res.guard) };
          steerCache.current.set(key, v);
          return v;
        }, (e) => ({ draft: "", why: steerWhy(e instanceof ApiRequestError ? e.code : ""), failed: true }))
          .finally(() => { if (inflight.current.get(id)?.p === p) inflight.current.delete(id); });
        run = { key, p };
        inflight.current.set(id, run);
      }
      return run.p;
    };
    void (async () => {
      let why: string | null = null;
      for (const id of near) {
        if (!fresh()) return;
        want.current = { [id]: `${id}:${k}` };
        setSteered({ [id]: { req: k, busy: !steerCache.current.has(`${id}:${k}`) } });
        const v = await one(id);
        if (!fresh()) return;
        if (!v) return;
        if (!v.why) { setSteered({ [id]: { req: k, busy: false, draft: v.draft } }); snd(sounds.landed); return; }
        why ??= v.why;
        if ((v as { failed?: boolean }).failed) break; // the model is out: a second bullet would say the same
      }
      want.current = {};
      setSteered({});
      setSteerNote({ k, why: why ?? "nothing in your CV could be reworded toward it" });
      snd(sounds.rejected);
    })();
  };
  // "Add it?": the offered bullet is taken into the tailoring by its first steer (tailor checks it is this owner's own
  // CV bullet), then the tailoring is read again so the bullet gets its row, with the draft, Keep and Undo.
  const adopt = async (o: { k: number; id: string }) => {
    const seq = ++steerSeq.current;
    setOffer(null); setSteerNote(null);
    want.current = { [o.id]: `${o.id}:${o.k}` };
    setAdding(o.id);
    snd(sounds.spawn);
    try {
      const res = await steerChecked(api, eventId, o.id, o.k, () => {}, () => seq === steerSeq.current);
      if (!res || seq !== steerSeq.current) return;
      learn(res);
      const why = draftBlocked(res.guard);
      setT(await api.tailoring(eventId));
      if (seq !== steerSeq.current) return;
      if (why) { setSteerNote({ k: o.k, why }); snd(sounds.rejected); return; }
      steerCache.current.set(`${o.id}:${o.k}`, { draft: res.draft, why: null });
      setSteered({ [o.id]: { req: o.k, busy: false, draft: res.draft } });
      snd(sounds.landed);
    } catch (e) {
      if (seq === steerSeq.current) { setSteerNote({ k: o.k, why: steerWhy(e instanceof ApiRequestError ? e.code : "") }); snd(sounds.limit); }
    } finally { setAdding((a) => (a === o.id ? null : a)); }
  };
  const toggle = (k: keyof typeof fold) => { snd((x) => sounds.sector(["how", "reqs", "tex"].indexOf(k), x)); setFold((f) => ({ ...f, [k]: !f[k] })); };
  return (
    <div className="tailor tv3" ref={root}>
      <header className="tv3-head">
        <p className="tv3-now m-0" role="status">
          {justReady && <span className="land">Ready. </span>}
          {nReq > 0
            ? <>Covers {nowCovered} of {nReq} things this job asks for{thenCovered > nowCovered && <> <span aria-hidden="true">→</span> {thenCovered} of {nReq} with {accepted > 0 && !open.length ? "your" : "these"} changes</>}</>
            : <>{open.length} suggested change{open.length === 1 ? "" : "s"} for this job. It lists no requirements Wavelength could read, so there are no chips to rewrite toward.</>}
        </p>
        {nReq > 0 && <span className="t-meta tv3-honest">Counts only requirements a line of your CV supports{nReq - thenCovered > 0 ? `; ${nReq - thenCovered} stay open, with nothing true to add` : ""}.</span>}
        <span className="tv3-ring" role="img" aria-label={`Match ${before} to ${could} out of 100`}>
          <svg viewBox="0 0 36 36" width="40" height="40" aria-hidden="true">
            <circle cx="18" cy="18" r="15" className="tv3-ring-bg" />
            <circle cx="18" cy="18" r="15" className="tv3-ring-fg" strokeDasharray={`${(could / 100) * 94.25} 94.25`} transform="rotate(-90 18 18)" />
          </svg>
          <span className="t-data">{before === could ? could : <>{before}<span aria-hidden="true">→</span>{could}</>}</span>
        </span>
        <Help label="the match score">Out of 100: how well your CV covers this job's requirements. For each requirement, the closest line of your CV (0 is about something else, 100 says the same thing), averaged. 60 means covered, the same bar as Search. The first number is your CV as written; after the arrow, with your suggested changes.</Help>
        {nReq > 0 && (
          <ul className="tv3-chips m-0 list-none p-0" aria-label="What the job asks for">
            {chipOrder.map((k) => { const r = reqs[k]!;
              if (kindOf(r) === "background") {
                const met = backgroundOf(r, cvText);
                return (
                  <li key={k}>
                    <button type="button" className="pill t-meta tv3-chip" data-kind="background" data-met={met} aria-pressed={infoChip === k}
                      title={`${r} (from your CV: ${met})`} onClick={() => { snd(sounds.unlock); setInfoChip(infoChip === k ? null : k); }}>
                      <span className="sr-only">Background, from your CV {met}: </span>{r}
                    </button>
                  </li>
                );
              }
              const state = (cov!.now[k] ?? 0) >= REQ_BAR ? "covered" : (preview!.now[k] ?? 0) >= REQ_BAR ? "soon" : "open";
              return (
                <li key={k}>
                  <button type="button" className="pill t-meta tv3-chip" data-state={state} aria-pressed={lit === k} title={noCv(k) ? `${r} (nothing in your CV yet)` : r}
                    data-noev={noEvidence === k ? "" : undefined}
                    data-nocv={noCv(k) ? "" : undefined}
                    onClick={() => { snd((x) => sounds.evidence(lit !== k, x)); setLit(lit === k ? null : k); if (lit === k) { steerSeq.current++; want.current = {}; setSteered({}); setNoEvidence(null); setSteerNote(null); setOffer(null); } else steerToward(k); }}>
                    <span className="sr-only">{state === "covered" ? "Covered: " : state === "soon" ? "Covered with your changes: " : "Not covered: "}</span>{r}
                  </button>
                </li>
              );
            })}
          </ul>
        )}
        {infoChip !== null && reqs[infoChip] && (
          <p className="tv3-noev t-meta m-0" role="status"><span aria-hidden="true">ⓘ </span>
            {{ met: "Met, from your CV", "not met": "Not met, from your CV", unclear: "Unclear from your CV" }[backgroundOf(reqs[infoChip]!, cvText)]}: “{reqs[infoChip]}”. A background ask: no bullet is rewritten for it.</p>
        )}
        {noEvidence !== null && reqs[noEvidence] && (
          <div className="tv3-noev" role="status">
            <p className="t-meta m-0"><span aria-hidden="true">ⓘ </span>Your CV has nothing on {kindOf(reqs[noEvidence]!) === "skill"
              ? skillLabels(reqs[noEvidence]!).join(", ") : <>“{reqs[noEvidence]}”</>} yet, so nothing is rewritten.</p>
            <GapQuestion requirement={reqs[noEvidence]!} api={api} />
          </div>
        )}
        {offer && reqs[offer.k] && (
          <p className="tv3-offer t-meta m-0" role="status"><span aria-hidden="true">ⓘ </span>
            Your {offer.section || "CV"} bullet “{offer.text.split(/\s+/).slice(0, 8).join(" ")}{offer.text.split(/\s+/).length > 8 ? "…" : ""}” covers {kindOf(reqs[offer.k]!) === "skill" ? skillLabels(reqs[offer.k]!).join(", ") : <>“{reqs[offer.k]}”</>}: add it?{" "}
            <button type="button" className="btn t-tab" disabled={adding !== null} onClick={() => void adopt(offer)}
              aria-label={`Add your ${offer.section || "CV"} bullet, rewritten toward ${reqs[offer.k]}`}>Add it</button>
          </p>
        )}
        {adding && <p className="tv3-nope t-meta m-0" role="status">Adding your bullet, rewritten toward the requirement…</p>}
        {steerNote && reqs[steerNote.k] && (
          <p className="tv3-steernote t-meta m-0" role="status"><span aria-hidden="true">ⓘ </span>
            Not rewritten toward “{reqs[steerNote.k]}”: {steerNote.why.replace(/\.$/, "")}. Your wording stays.</p>
        )}
        <div className="tv3-acts">
          <button type="button" className={`btn t-tab${open.length ? " primary" : ""}`} disabled={!open.length}
            title="Keeps every suggestion that passed the truth check"
            onClick={() => { snd(sounds.accept); setUndoAll(choice); setChoice({ ...choice, ...Object.fromEntries(open.map((r) => [r.b.bullet_id, r.rung])) }); }}>Keep all ({open.length})</button>
          {undoAll && <button type="button" className="btn ghost t-tab" onClick={() => { snd(sounds.unlock); setChoice(undoAll); setUndoAll(null); }}>↺ Undo keep all</button>}
          <button type="button" className="btn ghost t-tab" disabled={!Object.keys(choice).length}
            onClick={() => { snd(sounds.unlock); setChoice({}); setUndoAll(null); }}>Reset</button>
          <button type="button" className="btn ghost t-tab" aria-expanded={fold.how} onClick={() => toggle("how")}>How it works</button>
          {reqs.length > 0 && <button type="button" className="btn ghost t-tab tv3-reqs-toggle" aria-expanded={fold.reqs} onClick={() => toggle("reqs")}>What the job asks for ({reqs.length})</button>}
        </div>
        {nReq > 0 && <button type="button" className="btn ghost t-tab tv3-skimbtn" aria-expanded={skim} onClick={() => { snd((x) => sounds.sector(3, x)); setSkim(!skim); }}>Recruiter skim</button>}
        {skim && <Skim paper={paper} rows={rows} reqs={reqs} />}
        <div className="expand tv3-how" data-open={fold.how}>
          <div>
            <p className="t-meta m-0">Your CV, pulled toward {title}. A bullet gets a suggestion only when its rewrite covers one of the job's requirements better; the rest stay as you wrote them. Struck words go, underlined words come in. The tag under a suggestion names the requirement it serves.</p>
            <p className="t-meta m-0">Every rewrite was checked against your CV, so nothing is invented. A version that would add a claim is skipped and says so.</p>
            <p className="t-meta m-0">J and K move between suggestions, Y keeps, N drops. The .tex and the PDF carry only what you keep.</p>
          </div>
        </div>
      </header>

      <div className="tv3-stage" data-reqs={fold.reqs ? "open" : undefined}>
        <section className="tv3-sheet" aria-label="Your CV, as it reads now">
          {paper.map((sec, si) => (
            <div key={sec.name} className="tv3-sec">
              <h3 className="tv3-h t-eyebrow" data-first={si === 0 ? "" : undefined}>{sec.name}</h3>
              {sec.items.map((p) => {
                const hit = byId.get(p.id);
                if (!hit) return <div key={p.id} className="tv3-row"><p className="tv3-b">{p.text}</p></div>;
                const { r: { b, c, sg, rung, text: own, refused }, i } = hit;
                const st = steered[b.bullet_id];
                const drafted = c === undefined ? st?.draft : undefined;
                const text = drafted ?? own;
                const s = rungAt(b, rung, alts);
                const nAlts = b.ladder[rung]?.alternatives?.length ?? 0;
                const on = lit !== null && (s.addresses ?? []).includes(lit);
                const ctl = !!sg || c !== undefined || !!drafted;
                const state = c === undefined ? (sg || drafted ? "open" : "plain") : c === null ? "dropped" : "kept";
                const why = st && c === undefined ? reqs[st.req] : sg && c !== null && c !== LIVE ? reqs[sg.req] : undefined;
                const keep = () => {
                  snd(sounds.accept);
                  if (drafted) { setLive((q) => ({ ...q, [b.bullet_id]: drafted }));  setSteered((q) => { const n = { ...q }; delete n[b.bullet_id]; return n; }); setChoice({ ...choice, [b.bullet_id]: LIVE }); }
                  else setChoice({ ...choice, [b.bullet_id]: rung });
                };
                return (
                  <div key={p.id} role="group" aria-label={`Bullet ${i + 1}`} className="tv3-row" data-bid={b.bullet_id} data-state={state} data-cur={cur === b.bullet_id ? "" : undefined} data-lit={on ? "" : undefined}>
                    <div className="tv3-main">
                      <p className="tv3-b" title={c !== undefined && text !== b.original ? `Your wording: ${b.original}` : undefined}>
                        {c === undefined && (sg || drafted) ? <BulletDiff from={b.original} to={text} animate={!!drafted} /> : text}
                      </p>
                      {why && <p className="tv3-src t-meta m-0" title={`From your CV: ${b.original}`}>From your CV: “{b.original}”</p>}
                      {why && <p className="tv3-why t-meta m-0"><span aria-hidden="true">→ </span>{why}{sg?.lifts && c === undefined ? " (not covered by your CV yet)" : ""}</p>}
                      {st?.busy && <p className="tv3-nope t-meta m-0" role="status">Rewriting toward “{reqs[st.req]}”…</p>}
                      {refused && lit === null && (
                        <p className="tv3-nope t-meta m-0" title={`Not used: ${refusedWhy(refused.guard)}.`}><span aria-hidden="true">ⓘ </span>Not used: {refusedWhy(refused.guard)}.</p>
                      )}
                      {c === undefined && nAlts > 1 && (
                        <button type="button" className="linkbtn t-meta tv3-alt" onClick={() => { snd(sounds.variant); setAlts(cycleAlt(b, rung, alts, 1)); }}>
                          Another wording ({(alts[`${b.bullet_id}:${rung}`] ?? 0) + 1} of {nAlts})</button>
                      )}
                      <div className="tv3-livewrap">
                        {c === undefined && (
                          <LiveRow api={api} eventId={eventId} bulletId={b.bullet_id} n={i + 1} snd={snd}
                            requirement={lit ?? sg?.req ?? b.ladder.find((l) => l.addresses?.length)?.addresses?.[0] ?? (reqs.length ? 0 : null)}
                            reqLabel={reqs[lit ?? sg?.req ?? b.ladder.find((l) => l.addresses?.length)?.addresses?.[0] ?? 0] ?? ""}
                            onAccept={(t2) => { setLive((q) => ({ ...q, [b.bullet_id]: t2 })); setChoice({ ...choice, [b.bullet_id]: LIVE }); }} />
                        )}
                      </div>
                    </div>
                    {ctl && (
                      <div className="tv3-act">
                        {c === undefined ? (
                          <>
                            <button type="button" className="btn t-tab" onClick={keep} aria-label={`Keep bullet ${i + 1}`} disabled={!!(drafted && st?.checking)}
                              title={drafted && st?.checking ? "Checking the claims against your CV" : "Keep this rewrite (Y)"}>
                              {drafted && st?.checking ? <><span className="tv3-spin" aria-hidden="true" /> Keep</> : "✓ Keep"}</button>
                            <button type="button" className="btn ghost t-tab" aria-label={`Drop bullet ${i + 1}, keep your wording`} title="Keep your wording (N)"
                              onClick={() => { snd(sounds.reject); setChoice({ ...choice, [b.bullet_id]: null }); }}>✕</button>
                          </>
                        ) : (
                          <>
                            <span className={`pill t-meta ${c === null ? "" : "match"}`}>{c === null ? "Yours kept" : c === LIVE ? "Kept (fast draft)" : "Kept"}</span>
                            <button type="button" className="btn ghost t-tab" aria-label={`Undo bullet ${i + 1}`} title="Undo"
                              onClick={() => { snd(sounds.unlock); const n = { ...choice }; delete n[b.bullet_id]; setChoice(n); }}>↺</button>
                          </>
                        )}
                      </div>
                    )}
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
                      aria-label={`${r}: ${b0} before, ${n0} now`} onClick={() => { snd((x) => sounds.evidence(lit !== k, x)); setLit(lit === k ? null : k); }}>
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
          : <button type="button" className="btn t-tab" onClick={() => void doRender()} disabled={render.busy || !accepted}
              title={accepted ? undefined : "Keep at least one change first"}>{render.busy ? "Making the PDF…" : `Download tailored CV (PDF) · ${accepted} kept`}</button>}
        {applied.done ? <span className="pill match t-eyebrow">Applied</span>
          : <button type="button" className={`btn t-tab${open.length ? "" : " primary"}`} onClick={() => void markApplied()} disabled={applied.busy}>{applied.busy ? "Saving…" : "Mark applied"}</button>}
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
  // Each batch that lands while the editor watches ticks once (none on load: the first count is the baseline).
  const seen = useRef<number | null>(null);
  useEffect(() => {
    if (!p) return;
    const d = p.done;
    if (seen.current !== null && d > seen.current) tailorSound(sounds.landed, root.current);
    seen.current = d;
  }, [p, root]);
  const frac = p ? (p.stage === "writing" ? (p.done / Math.max(1, p.total)) * 0.7 : p.stage === "checking" ? 0.8 : 0.92) : 0.05;
  return (
    <div className="tailor tv3" ref={root}>
      <header className="tv3-head">
        <Working status="working" label={line} />
        <div className="tv3-progress" role="progressbar" aria-label="Tailoring progress" aria-valuemin={0} aria-valuemax={100} aria-valuenow={Math.round(frac * 100)}>
          <span style={{ transform: `scaleX(${frac})` }} />
        </div>
        <p className="t-meta m-0">Five versions of each bullet, from your wording to the job's. The controls fill in beside the paper as they are written.</p>
        {/* The requirements are known before any bullet is written: shown at once, pressable once the bullets land. */}
        {!!t?.requirements?.length && (
          <ul className="tv3-chips m-0 list-none p-0" aria-label="What the job asks for (pressable once written)">
            {t.requirements.map((r, k) => <li key={k}><span className="pill t-meta tv3-chip-wait" title={r}>{r}</span></li>)}
          </ul>
        )}
      </header>
      {paper.length > 0 && (
        <div className="tv3-stage">
          <section className="tv3-sheet" aria-label="Your CV, as it reads now">
            {paper.map((sec, si) => (
              <div key={sec.name} className="tv3-sec">
                <h3 className="tv3-h t-eyebrow" data-first={si === 0 ? "" : undefined}>{sec.name}</h3>
                {sec.items.map((b) => {
                  const i = idx.get(b.id);
                  const done = i !== undefined && (written.has(b.id) || (p && p.stage !== "writing"));
                  return (
                    <div key={b.id} role={i === undefined ? undefined : "group"} aria-label={i === undefined ? undefined : `Bullet ${i + 1}`} className="tv3-row" data-state={i === undefined ? "plain" : done ? "written" : "writing"}>
                      <div className="tv3-main"><p className="tv3-b">{b.text}</p></div>
                      {i !== undefined && <div className="tv3-act"><span className="t-meta">{done ? (p?.stage === "writing" ? "written · checking next" : "written") : "writing…"}</span></div>}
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

/** A failed PDF in plain words (e2e-live P0 #1 showed the raw "tailor: invalid cv:"); the choices stay put. */
export function renderWhy(msg: string): string {
  const reason = msg.replace(/^tailor:\s*/i, "").replace(/^invalid cv:\s*/i, "").trim();
  const head = "Couldn't make the PDF";
  if (isNetworkError(reason)) return `${head}: couldn't reach Wavelength. Check your connection, then press Render PDF again; your choices are kept.`;
  if (/not found|404/i.test(reason)) return `${head}: this tailoring is gone. Open Tailor CV again to rewrite it.`;
  if (/unavailable|503|502|timeout/i.test(reason)) return `${head}: the PDF service is busy. Try again in a minute; your choices are kept.`;
  return reason ? `${head} (${reason}). Try again; your choices are kept.` : `${head}. Try again; your choices are kept.`;
}

const STOP = new Set(["with", "and", "the", "for", "that", "from", "your", "you", "our", "are", "have", "will", "experience", "years", "ability", "strong", "knowledge", "understanding", "working", "work"]);
/** The words worth finding in a CV: a requirement's longer words, lower case, without filler. */
export const reqWords = (reqs: string[]) => new Set(reqs.flatMap((r) => r.toLowerCase().split(/[^\p{L}\p{N}+#.]+/u)).map((w) => w.replace(/^\.+|\.+$/g, "")).filter((w) => w.length >= 3 && !STOP.has(w)));

function lit(text: string, words: Set<string>) {
  return text.split(/(\s+)/).map((w, k) => (words.has(w.toLowerCase().replace(/[^\p{L}\p{N}+#.]/gu, "").replace(/^\.+|\.+$/g, "")) ? <mark key={k} className="tv3-hit">{w}</mark> : w));
}

/**
 * An optional view, below the coverage header: the top third of the CV, before and with the suggested changes, with
 * the job's words lit. It shows what a scanner (an ATS or a quick read) can find, not where a recruiter's eye lands
 * first (that is names, titles and dates), so it is a toggle and not the headline.
 */
function Skim({ paper, rows, reqs }: { paper: ReturnType<typeof paperOf>; rows: { b: { bullet_id: string }; text: string }[]; reqs: string[] }) {
  const words = useMemo(() => reqWords(reqs), [reqs]);
  const after = new Map(rows.map((r) => [r.b.bullet_id, r.text]));
  const items = paper.flatMap((s) => s.items);
  const top = items.slice(0, Math.max(1, Math.ceil(items.length / 3)));
  const hits = (texts: string[]) => texts.reduce((n, t) => n + [...words].filter((w) => t.toLowerCase().includes(w)).length, 0);
  const a = top.map((i) => i.text), b = top.map((i) => after.get(i.id) ?? i.text);
  return (
    <div className="tv3-skim" role="region" aria-label="Recruiter skim">
      <p className="t-meta m-0">The top third of your CV, as a quick scan finds it. The job's words are lit: {hits(a)} found before, {hits(b)} with your changes.</p>
      {[["Before", a], ["With these changes", b]].map(([name, list]) => (
        <div key={name as string} className="tv3-skim-col">
          <h4 className="t-eyebrow m-0">{name as string}</h4>
          <ul className="m-0 list-none p-0">{(list as string[]).map((t, k) => <li key={k} className="t-meta">{lit(t, words)}</li>)}</ul>
        </div>
      ))}
    </div>
  );
}
