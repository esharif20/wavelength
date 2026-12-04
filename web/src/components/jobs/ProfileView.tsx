import { lazy, Suspense, useCallback, useEffect, useId, useRef, useState } from "react";
import { aimOf, stretchText } from "../../lib/aim";
import type { Profile } from "../../lib/jobtypes";
import { href, useRoute } from "../../lib/route";
import { Mark, Scrub } from "../bits";
import { Fold, Help } from "../bits/Help";
import { Arrow, Upload } from "../shell/Icons";
import { devTools } from "../../lib/devtools";
import { CompileFailure, isNetworkError, plainError } from "../editor/client";
import { PdfView, preloadPdfJs } from "../editor/PdfView";
import { STAGES, UploadProgress, type UploadStage } from "./UploadProgress";
import { IsoGrid, Panel, Tabs, tabPanelProps } from "../shell/Panel";
import { Dial } from "./Dial";
import { noProfile, ProfileError, SampleLine, useJobs } from "./JobRadar";
import { TastePanel } from "../taste/TastePanel";
import { AboutYou } from "./AboutYou";
import { WhatYouWant } from "./WhatYouWant";
import { Connections } from "./Connections";
import { CaptureBookmarklet } from "../capture/CaptureBookmarklet";
import { LoopsPanel } from "../loops/LoopsPanel";
import { isIos, isStandalone, pushPlatform, savedToken, saveToken } from "../../lib/push";

export function ProfileView() {
  const { profile, sample } = useJobs();
  if (profile.state === "error" && !noProfile(profile)) return <ProfileError load={profile} />;
  const p = profile.state === "ready" ? profile.data : null;
  // The stage beside the upload says what the upload is doing, not "No CV yet" (e2e-live #5).
  const [uploading, setUploading] = useState<UploadStage | null>(null);
  // Edit source folds both rails to a labelled strip: with them open the paper was about 360 px wide at 1512
  // and stacked under the source at 1280, too small to read (final-live P1). Either rail opens again on demand.
  const [editing, setEditing] = useState(false);
  const [unfold, setUnfold] = useState({ cv: false, aim: false });
  const foldCv = editing && !unfold.cv;
  const foldAim = editing && !unfold.aim;
  const foldBtn = (side: "cv" | "aim") => editing
    ? <button type="button" className="btn ghost t-tab" onClick={() => setUnfold({ ...unfold, [side]: false })}>Fold</button>
    : undefined;
  return (
    <div className="bench no-dock jobs"
      style={editing ? { gridTemplateColumns: `${foldCv ? "2.75rem" : "var(--list-w)"} minmax(0, 1fr) ${foldAim ? "2.75rem" : "var(--details-w)"}` } : undefined}>
      {foldCv && <RailTab area="a-list" label="Your CV" onOpen={() => setUnfold({ ...unfold, cv: true })} />}
      <Panel area="a-list" title="Your CV" titleId="cv-title" className={foldCv ? "hidden!" : ""} actions={foldBtn("cv")}>
        <SampleLine />
        <div className="scroll flex flex-1 flex-col gap-4 p-4">
          <p className="t-meta m-0" data-testid="profile-help">Your CV<Help label="your CV">It is read in your browser, and you can replace or delete it any time.</Help></p>
          <Steps p={p} />
          {p && (
            <dl className="facts" aria-label="What we hold">
              <dt>Bullets</dt><dd>{p.bullets.length} in {new Set(p.bullets.map((b) => b.section)).size} section{new Set(p.bullets.map((b) => b.section)).size === 1 ? "" : "s"}</dd>
              <dt>Skills</dt><dd>{p.skills.length} found</dd>
              <dt>Aim</dt><dd>{aimOf(p).map((s) => s.label).join(" · ") || "not set"}</dd>
            </dl>
          )}
          <Fold label="Replace your CV" bare={!p} force={uploading !== null}><UploadBox has={!!p} onStage={setUploading} /></Fold>
          {p && <Fold label="How it's going" summary="last 30 days"><LoopsPanel /></Fold>}
          {p && <Connections />}
          {p && <WatchCompany />}
          {p && !sample && <More><NotifyMe /><CalendarFeed /><CaptureBookmarklet /></More>}
          {p && <DeleteData />}
        </div>
      </Panel>
      <section aria-label="What we read from your CV" className="panel a-stage relative overflow-hidden">
        <div className="relative flex min-h-0 flex-1 flex-col bg-stage">
          <IsoGrid />
          <div className="scroll relative z-[1] flex-1 p-4">
            {p ? <CvStage p={p} onEditing={setEditing} /> : <EmptyStage loading={profile.state === "loading"} stage={uploading} />}
          </div>
        </div>
      </section>
      {foldAim && <RailTab area="a-details" label="Aim" onOpen={() => setUnfold({ ...unfold, aim: true })} />}
      <Panel area="a-details" title="Aim" titleId="aim-title" className={foldAim ? "hidden!" : ""} actions={foldBtn("aim")}>
        {p ? <div className="scroll min-h-0 flex-1"><p className="t-meta m-0 px-4 pt-3">Aim<Help label="Aim">It tilts which jobs rise to the top: the role you aim for, how far to stretch toward it, and how many jobs a day.</Help></p><Aim p={p} /><div className="flex flex-col gap-4 px-4 pb-4"><WhatYouWant /><Fold label="About you" summary="private, for eligibility checks"><AboutYou /></Fold><More label="More: taste"><Taste /></More></div></div> : <p className="t-meta m-0 p-4">Upload a CV first. Then set the role you are aiming for and how far to stretch toward it.</p>}
      </Panel>
    </div>
  );
}

/** A folded rail: one narrow button, its label read top to bottom, that opens the rail again. */
function RailTab({ area, label, onOpen }: { area: string; label: string; onOpen(): void }) {
  return (
    <button type="button" className={`panel ${area} t-tab items-center justify-start px-0 py-4 [writing-mode:vertical-rl]`} aria-expanded={false}
      aria-label={`Show ${label}`} title={`Show ${label}`} onClick={onOpen}>
      {label}
    </button>
  );
}

/** One fold for the setup that is not on the way to a job: closed until asked for, so the page has one path. */
function More({ children, label = "More" }: { children: React.ReactNode; label?: string }) {
  const [open, setOpen] = useState(false);
  const id = useId();
  return (
    <div className="flex flex-col gap-3">
      <button type="button" className="group-row-btn t-tab self-start" aria-expanded={open} aria-controls={id} onClick={() => setOpen(!open)}>
        <span aria-hidden="true" className={`inline-block transition-transform ${open ? "rotate-90" : ""}`}>›</span> {label}
      </button>
      {open && <div id={id} className="flex flex-col gap-5">{children}</div>}
    </div>
  );
}

/** ui2's Taste mirror (GET /taste); accepting a proposal moves that dial on the profile. */
function Taste() {
  const { api, profile, setProfile } = useJobs();
  const p = profile.state === "ready" ? profile.data : null;
  // Refetch when the CV changes (an upload makes the profile subscription Taste reads), not on every render.
  const cv = p ? p.bullets.map((b) => b.id).join(",") : "";
  const load = useCallback(() => api.taste(), [api, cv]); // eslint-disable-line react-hooks/exhaustive-deps
  return (
    <div className="border-t" style={{ borderColor: "var(--line-soft)" }}>
      <TastePanel key={cv} load={load} accept={async (x) => {
        const r = await api.patchProfile({ weights: { ...(p?.weights ?? {}), [x.concept]: x.to } });
        setProfile(r.profile);
      }} />
    </div>
  );
}

function Steps({ p }: { p: Profile | null }) {
  const steps = [
    ["Upload your CV", !!p],
    ["Check what we read", !!p && p.bullets.length > 0],
    ["Say what you're open to", !!p && aimOf(p).length > 0],
  ] as const;
  // Once every step is done the checklist has nothing to say: only the way on stays.
  if (steps.every(([, done]) => done)) return <a className="btn primary t-tab self-start no-underline" href={href("jobs")}>Open your inbox <Arrow /></a>;
  return (
    <ol className="m-0 flex list-none flex-col gap-2 p-0" aria-label="Setup">
      {steps.map(([t, done]) => (
        <li key={t} className="flex items-center gap-2"><Mark status={done ? "done" : "pending"} size={16} /><span className="t-body">{t}</span></li>
      ))}
      {p && <li className="mt-1"><a className="btn primary t-tab no-underline" href={href("jobs")}>Open your inbox <Arrow /></a></li>}
    </ol>
  );
}

function UploadBox({ has, onStage }: { has: boolean; onStage?(s: UploadStage | null): void }) {
  const { api, setProfile, sample, profile } = useJobs();
  const input = useRef<HTMLInputElement>(null);
  const [busy, setBusy] = useState(false);
  const [msg, setMsg] = useState<{ ok: boolean; text: string } | null>(null);
  const [over, setOver] = useState(false);
  // JR-57: the stages the upload really goes through; Retry sends the same file again.
  const [stage, setStage] = useState<UploadStage | null>(null);
  useEffect(() => { onStage?.(stage); }, [stage]); // eslint-disable-line react-hooks/exhaustive-deps
  const [got, setGot] = useState<{ skills: number; bullets: number } | null>(null);
  const [failed, setFailed] = useState<string | null>(null);
  const last = useRef<File | undefined>(undefined);
  const fill = profile.state === "ready" ? profile.data.fill_stats ?? null : null;
  useEffect(() => {
    if (stage !== "inbox") return;
    const t = window.setTimeout(() => setStage("done"), fill ? 1800 : 6000);
    return () => window.clearTimeout(t);
  }, [stage, !!fill]); // eslint-disable-line react-hooks/exhaustive-deps
  // Dev only: walk the stages with made-up counts, no request, and hold on each so it can be looked at.
  const simulate = () => {
    setFailed(null); setMsg(null); setGot({ skills: 14, bullets: 22 }); setStage("uploading");
    (["reading", "skills", "inbox"] as const).forEach((st, i) => window.setTimeout(() => setStage(st), (i + 1) * 4000));
  };
  const send = async (file: File | undefined) => {
    if (!file) return;
    last.current = file;
    if (!/\.tex$/i.test(file.name)) { setMsg({ ok: false, text: "That isn't a .tex file. Export your CV's LaTeX source and upload that." }); return; }
    setBusy(true); setMsg(null); setFailed(null); setGot(null); setStage("uploading");
    try {
      const tex = await readText(file);
      setStage("reading");
      const p = await api.uploadCv(tex);
      setGot({ skills: p.skills.length, bullets: p.bullets.length });
      setStage("skills");
      setProfile(p);
      window.setTimeout(() => setStage((s) => (s === "skills" ? "inbox" : s)), 700);
      setMsg({ ok: true, text: `Read ${p.bullets.length} bullets from ${file.name}.` });
    } catch (e) {
      setFailed(plainUploadError(e));
    } finally { setBusy(false); }
  };
  return (
    <div className="flex flex-col gap-2">
      {!has && <span className="t-label">Upload your CV</span>}
      <label className={`dropzone ${over ? "is-over" : ""}`}
        onDragOver={(e) => { e.preventDefault(); setOver(true); }} onDragLeave={() => setOver(false)}
        onDrop={(e) => { e.preventDefault(); setOver(false); void send(e.dataTransfer.files[0]); }}>
        <Upload size={20} />
        <span className="t-body">{busy ? "Working…" : "Drop a .tex file, or choose one"}</span>
        <input ref={input} type="file" accept=".tex,text/x-tex" className="sr-only" aria-label="CV file (.tex)" disabled={busy}
          onChange={(e) => void send(e.target.files?.[0])} />
      </label>
      <p className="t-meta m-0">
        {sample ? "Read in your browser; nothing is sent." : "Stored privately."}
        <Help label="how your CV is stored">{sample ? "" : "Only you and the server read it. "}The LaTeX is read as text and never run. Deleted 90 days after you last use Job Radar.</Help>
      </p>
      {devTools(sample) && <button type="button" className="btn ghost t-tab self-start" onClick={simulate}>Simulate upload</button>}
      {stage && <UploadProgress stage={stage} skills={got?.skills} bullets={got?.bullets} fill={fill} error={failed} onRetry={() => void send(last.current)} />}
      {msg && <p className={`t-meta m-0 ${msg.ok ? "text-match-text" : "text-fault"}`} role={msg.ok ? "status" : "alert"}>{msg.text}</p>}
    </div>
  );
}

/**
 * JR-32b: push to this device. Asks for permission only when clicked, then registers the FCM token with the
 * api (POST /push/devices). Notifications carry a title, a company and a link: no CV text.
 */
function NotifyMe() {
  const { api } = useJobs();
  const push = pushPlatform();
  const [on, setOn] = useState(() => !!savedToken() && push.supported() && push.permission() === "granted");
  const [busy, setBusy] = useState(false);
  const [msg, setMsg] = useState<{ ok: boolean; text: string } | null>(null);
  const run = async (f: () => Promise<void>) => {
    setBusy(true); setMsg(null);
    try { await f(); } catch (e) { setMsg({ ok: false, text: e instanceof Error ? e.message : "That didn't work." }); } finally { setBusy(false); }
  };
  const enable = () => run(async () => {
    const perm = push.permission() === "granted" ? "granted" : await push.requestPermission();
    if (perm !== "granted") { setMsg({ ok: false, text: perm === "denied" ? "Notifications are blocked for this site. Allow them in the browser's site settings, then try again." : "No notifications without permission." }); return; }
    const token = await push.token();
    await api.addPushDevice(token);
    saveToken(token); setOn(true);
    setMsg({ ok: true, text: "This device will get a notification for new picks, hiring-soon companies, ready ladders and closing deadlines." });
  });
  const disable = () => run(async () => {
    const token = savedToken();
    if (token) await api.removePushDevice(token);
    await push.forget();
    saveToken(null); setOn(false);
    setMsg({ ok: true, text: "Notifications off for this device." });
  });
  const test = () => run(async () => { await push.test(); setMsg({ ok: true, text: "Test sent. It should show on this device now." }); });
  const ios = isIos();
  return (
    <div className="flex flex-col gap-2 border-t pt-3" style={{ borderColor: "var(--line-soft)" }}>
      <span className="t-label">Notify me</span>
      {!push.supported() ? (
        <p className="t-meta m-0">{ios && !isStandalone() ? "On iPhone, add Wavelength to your Home Screen first (Share, then Add to Home Screen), then open it from there. Needs iOS 16.4 or later." : "This browser can't show push notifications."}</p>
      ) : (
        <>
          <p className="t-meta m-0">A notification on this device when a job reaches you, even with the tab closed.</p>
          <div className="flex flex-wrap items-center gap-2">
            {on ? (
              <>
                <span className="pill match t-label">On for this device</span>
                <button type="button" className="btn ghost t-tab" onClick={() => void test()} disabled={busy}>Send a test</button>
                <button type="button" className="btn ghost t-tab" onClick={() => void disable()} disabled={busy}>Turn off</button>
              </>
            ) : <button type="button" className="btn ghost t-tab" onClick={() => void enable()} disabled={busy}>Notify me on this device</button>}
          </div>
          {ios && <p className="t-meta m-0">iPhone needs iOS 16.4 or later, with Wavelength added to the Home Screen.</p>}
        </>
      )}
      <p className={`t-meta m-0 ${msg && !msg.ok ? "text-fault" : ""}`} role="status">{msg?.text}</p>
    </div>
  );
}

/** JR-27: a secret .ics feed of my closing dates and interviews, for any calendar app. Owner only. */
function CalendarFeed() {
  const { api, reloadProfile } = useJobs();
  const [url, setUrl] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [msg, setMsg] = useState<{ ok: boolean; text: string } | null>(null);
  const run = async (f: () => Promise<void>) => {
    setBusy(true); setMsg(null);
    try { await f(); } catch (e) { setMsg({ ok: false, text: e instanceof Error ? e.message : "That didn't work." }); } finally { setBusy(false); }
  };
  const make = (again: boolean) => run(async () => {
    const r = await api.calendarToken();
    setUrl(new URL(r.path, api.base ?? location.origin).toString());
    reloadProfile();
    setMsg({ ok: true, text: again ? "New link made. The old one stops working." : "Link made. Add it to your calendar app." });
  });
  const off = () => run(async () => { await api.deleteCalendarToken(); setUrl(null); reloadProfile(); setMsg({ ok: true, text: "Calendar feed turned off." }); });
  const copy = async () => { await navigator.clipboard?.writeText(url!); setMsg({ ok: true, text: "Link copied." }); };
  return (
    <div className="flex flex-col gap-2 border-t pt-3" style={{ borderColor: "var(--line-soft)" }}>
      <span className="t-label">Deadlines in your calendar</span>
      {!url ? (
        <>
          <p className="t-meta m-0">A private link to closing dates and interviews. Anyone with the link can read it.</p>
          <button type="button" className="btn ghost t-tab self-start" onClick={() => void make(false)} disabled={busy}>Make a calendar link</button>
        </>
      ) : (
        <>
          <label htmlFor="cal-url" className="sr-only">Calendar link</label>
          <input id="cal-url" readOnly value={url} className="field t-data w-full" onFocus={(e) => e.currentTarget.select()} />
          <div className="flex flex-wrap items-center gap-2">
            <button type="button" className="btn ghost t-tab" onClick={() => void copy()}>Copy</button>
            <a className="btn ghost t-tab no-underline" href={url.replace(/^https?:/, "webcal:")}>Open in calendar</a>
            <button type="button" className="btn ghost t-tab" onClick={() => void make(true)} disabled={busy}>New link</button>
            <button type="button" className="btn ghost t-tab" onClick={() => void off()} disabled={busy}>Turn off</button>
          </div>
        </>
      )}
      <p className={`t-meta m-0 ${msg && !msg.ok ? "text-fault" : ""}`} role="status">{msg?.text}</p>
    </div>
  );
}

/**
 * Coverage: name a company and its public job board (Greenhouse, Lever, Ashby or Workable) is found, checked to be
 * theirs, and polled from now on, its jobs fetched at once. The same lookup a search makes for a company it names.
 */
function WatchCompany() {
  const { api } = useJobs();
  const [name, setName] = useState("");
  const [st, setSt] = useState<{ state: "idle" | "busy" | "done" | "error"; line?: string }>({ state: "idle" });
  const go = async () => {
    const n = name.trim();
    if (!n) return;
    setSt({ state: "busy" });
    try {
      const r = (await api.discover({ company: n })).results[0];
      const line = !r ? "No board found"
        : r.status === "added" ? `${r.company}: ${r.roles} ${r.roles === 1 ? "role" : "roles"} · watching`
        : r.status === "known" ? `${r.company ?? n}: already watched`
        : r.status === "capped" ? "Lookups used today"
        : "No public board found";
      setSt({ state: "done", line });
      if (r?.status === "added") setName("");
    } catch (e) { setSt({ state: "error", line: plainError(e, "Couldn't look it up.") }); }
  };
  return (
    <form className="flex flex-col gap-2" onSubmit={(e) => { e.preventDefault(); void go(); }}>
      <span className="flex items-center"><label htmlFor="watch-co" className="t-label">Watch a company</label>
        <Help label="Watch a company">We look for its public jobs board on Greenhouse, Lever, Ashby or Workable, check it is theirs, and add it as a source.</Help></span>
      <div className="flex gap-2">
        <input id="watch-co" className="field t-body min-w-0 flex-1" value={name} maxLength={80} placeholder="e.g. Brindlewood" onChange={(e) => setName(e.target.value)} />
        <button type="submit" className="btn ghost t-tab" disabled={st.state === "busy" || !name.trim()}>{st.state === "busy" ? "Looking…" : "Watch"}</button>
      </div>
      <p className={`t-meta m-0 empty:hidden ${st.state === "error" ? "text-fault" : ""}`} role="status">{st.state === "done" || st.state === "error" ? st.line : ""}</p>
    </form>
  );
}

function DeleteData() {
  const { api, reloadProfile } = useJobs();
  const [ask, setAsk] = useState(false);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string | null>(null);
  const del = async () => {
    setBusy(true); setErr(null);
    try { await api.deleteProfile(); reloadProfile(); }
    catch (e) { setErr(e instanceof Error ? e.message : "Delete failed."); setBusy(false); }
  };
  return (
    <div className="mt-auto flex flex-col gap-2 border-t pt-4" style={{ borderColor: "var(--line-soft)" }}>
      <span className="t-label">Your data</span>
      {!ask ? (
        <button type="button" className="btn danger t-tab self-start" onClick={() => setAsk(true)}>Delete my data</button>
      ) : (
        <div role="group" aria-labelledby="del-q" className="flex flex-col gap-2 border p-3" style={{ borderColor: "var(--fault)" }}>
          <p id="del-q" className="t-body m-0">Delete your CV, profile, applications and tailored PDFs? This can't be undone.</p>
          <div className="flex gap-2">
            <button type="button" className="btn stop t-tab" onClick={() => void del()} disabled={busy}>{busy ? "Deleting…" : "Delete everything"}</button>
            <button type="button" className="btn ghost t-tab" onClick={() => setAsk(false)} disabled={busy}>Keep it</button>
          </div>
        </div>
      )}
      {err && <p role="alert" className="t-meta m-0 text-fault">{err}</p>}
    </div>
  );
}

function EmptyStage({ loading, stage }: { loading: boolean; stage: UploadStage | null }) {
  const working = stage && stage !== "done" ? STAGES.find((s) => s.id === stage)?.label : null;
  if (working) return (
    <div className="mx-auto mt-16 max-w-[52ch] border bg-panel p-6" style={{ borderColor: "var(--line)" }} role="status" data-testid="reading-cv">
      <h3 className="t-object m-0">{working}…</h3>
      <p className="t-lede mb-0">Pulling out each bullet, your skills, seniority and where you can work, then matching jobs against them. A real CV can take a minute; this page fills in when it is done.</p>
    </div>
  );
  return (
    <div className="mx-auto mt-16 max-w-[52ch] border bg-panel p-6" style={{ borderColor: "var(--line)" }}>
      <h3 className="t-object m-0">{loading ? "Loading your profile" : "No CV yet"}</h3>
      {!loading && <p className="t-lede mb-0">Upload your CV's .tex source. We pull out each bullet, your skills, seniority and where you can work, then match jobs against them.</p>}
    </div>
  );
}

// CodeMirror and PDF.js load only when the owner opens the editor.
const CvEditor = lazy(() => import("../editor/CvEditor"));

type PdfState = { state: "loading" } | { state: "ready"; url: string; pages: number } | { state: "error"; message: string }
  | { state: "paper"; bytes: ArrayBuffer; fresh: boolean };

/** The CV as it prints (the compiled PDF of the owner's own .tex) by default; "What we read" shows the bullets we matched on. */
function CvStage({ p, onEditing }: { p: Profile; onEditing?(on: boolean): void }) {
  const { api, sample, setProfile } = useJobs();
  type View = "pdf" | "read" | "edit";
  const [view, setView] = useState<View>(sample ? "read" : "pdf");
  const [pdf, setPdf] = useState<PdfState>({ state: "loading" });
  const [pages, setPages] = useState(0);
  const cv = p.bullets.map((b) => b.id).join(",");
  const editor = api.cvEditor;
  const [retry, setRetry] = useState(0);
  // A missing skill picked on Market > Families arrives as #/profile?skill=&lift=: the editor opens with it named.
  const q = useRoute().query;
  const ask = q?.skill ? { skill: q.skill.slice(0, 80), lift: Math.max(0, Number(q.lift) || 0), family: (q.family ?? "").slice(0, 80) } : null;
  useEffect(() => { if (ask && !sample && editor) setView("edit"); }, [ask?.skill]); // eslint-disable-line react-hooks/exhaustive-deps
  // Profile opening starts latex and PDF.js at once, so a compile or an edit later on does not wait for either.
  useEffect(() => { if (!sample && editor) { void editor.warm(); preloadPdfJs(); } }, [sample, editor]);
  useEffect(() => {
    if (sample) { setPdf({ state: "error", message: "The sample CV has no PDF." }); return; }
    // The editor draws its own live preview.
    if (view === "edit") return;
    let live = true;
    const fail = (e: unknown) => live && setPdf((was) => was.state === "paper" ? was : { state: "error", message: e instanceof Error ? e.message : "It did not compile." });
    if (editor) {
      // The cached paper of this source shows at once (it compiled every open before: about 2 s warm, 6 s cold).
      // A stale one (the last source compiled) shows while a fresh compile runs, then the fresh one swaps in.
      const ac = new AbortController();
      editor.cachedPdf(ac.signal).then((c) => {
        if (!live) return;
        if (c) setPdf({ state: "paper", bytes: c.pdf, fresh: c.fresh });
        if (c?.fresh) return;
        if (!c) setPdf({ state: "loading" });
        return editor.freshPdf(ac.signal).then((b) => live && setPdf({ state: "paper", bytes: b, fresh: true }));
      }).catch((e: unknown) => {
        // TeX refused the source: say so. Anything else (an api without the cache, the mock site) falls back to
        // the signed-URL compile this view used before.
        if (!live || e instanceof CompileFailure) return fail(e);
        return api.cvPdf().then((r) => live && setPdf((was) => was.state === "paper" ? was : { state: "ready", url: r.pdf_url, pages: r.pages }), fail);
      });
      return () => { live = false; ac.abort(); };
    }
    setPdf({ state: "loading" });
    api.cvPdf().then((r) => live && setPdf({ state: "ready", url: r.pdf_url, pages: r.pages }), fail);
    return () => { live = false; };
  }, [api, sample, cv, view === "edit", retry]); // eslint-disable-line react-hooks/exhaustive-deps
  // A CV that will not compile still has its bullets: fall back to them rather than an empty stage.
  const showPdf = view === "pdf" && pdf.state !== "error";
  const tab: View = view === "edit" ? "edit" : showPdf ? "pdf" : "read";
  useEffect(() => { onEditing?.(tab === "edit"); return () => onEditing?.(false); }, [tab === "edit"]); // eslint-disable-line react-hooks/exhaustive-deps
  return (
    <div className="flex h-full min-h-[420px] flex-col gap-3">
      <div className="flex flex-wrap items-center gap-3">
        {/* The same filled tabs as every other view switch (impeccable #18). */}
        <Tabs<View> idPrefix="cvview" label="CV view" value={tab} onChange={setView}
          tabs={[{ id: "pdf", label: "As it prints", disabled: pdf.state === "error" }, { id: "read", label: "What we read" },
            { id: "edit", label: "Edit source", disabled: sample || !editor }]} />
        {tab !== "edit" && <p className="t-meta m-0" role="status">
          {pdf.state === "loading" && view === "pdf" ? "Compiling your CV." : pdf.state === "ready" && showPdf ? `${pdf.pages} page${pdf.pages === 1 ? "" : "s"}`
            : pdf.state === "paper" && showPdf ? (pdf.fresh ? (pages ? `${pages} page${pages === 1 ? "" : "s"}` : "") : "Updating…") : ""}
          {pdf.state === "error" && (sample ? <span className="pill below t-label">Sample: no PDF</span> : (
            // A dropped request said "No PDF: Failed to fetch" (final-live P1): plain words, one chip, the one action that helps.
            <span className="inline-flex min-w-0 items-center gap-2">
              {/* Two words in the chip, the reason in its title (final-4 N8: the sentence was clipped mid-word). */}
              <span className="pill fault t-label" title={isNetworkError(pdf.message) ? "Couldn't reach Wavelength" : pdf.message}>
                No PDF<span className="sr-only">: {isNetworkError(pdf.message) ? "couldn't reach Wavelength" : pdf.message}</span></span>
              <button type="button" className="linkbtn" onClick={() => setRetry((n) => n + 1)}>Try again</button>
            </span>
          ))}
        </p>}
      </div>
      {ask && <SkillAsk {...ask} />}
      <div {...tabPanelProps("cvview", tab)} className="flex min-h-0 flex-1 flex-col">
      {tab === "edit" && editor ? (
        <Suspense fallback={<p className="t-meta m-0" role="status">Loading the editor.</p>}>
          <CvEditor api={editor} onProfile={setProfile} />
        </Suspense>
      ) : showPdf ? (
        pdf.state === "paper"
          ? <div className="grid min-h-[480px] flex-1"><PdfView pdf={pdf.bytes} label="Your CV as it prints" onDrawn={(n) => setPages(n)} /></div>
          : pdf.state === "ready"
          ? <PdfSheet title="Your CV as it prints" url={pdf.url} pages={pdf.pages} />
          : <p className="t-meta m-0">Compiling your CV.</p>
      ) : <Bullets p={p} />}
      </div>
    </div>
  );
}

/**
 * A compiled PDF shown as paper: the frame is sized to the pages themselves (US letter, fit to width, no viewer
 * toolbar), so no viewer surround shows. The paper stays white in dark mode, on the themed stage with a soft
 * shadow; color-scheme light stops the browser painting an opaque white canvas behind a light document.
 */
/** The skill to name, from Market > Families. A suggestion, not an edit: only the owner knows where they used it. */
function SkillAsk({ skill, lift, family }: { skill: string; lift: number; family: string }) {
  return (
    <p className="skill-ask t-meta m-0" role="status">
      <span className="pill below t-label">{skill}</span>
      {lift > 0 && <span><span className="t-data">+{lift}</span> {family ? `${family} ` : ""}{lift === 1 ? "job" : "jobs"} over your bar</span>}
      <span>Name it in a bullet where you used it.</span>
      <a className="linkbtn ml-auto" href={href("profile")} aria-label="Dismiss the suggestion">Dismiss</a>
    </p>
  );
}

export function PdfSheet({ title, url, pages }: { title: string; url: string; pages: number }) {
  const n = Math.max(1, pages || 1);
  return (
    <div className="pdf-sheet" style={{ aspectRatio: `8.5 / ${11 * n}` }}>
      <iframe title={title} src={`${url}#toolbar=0&navpanes=0&view=FitH`} />
    </div>
  );
}

/** The own dial a bullet speaks to, by shared words (the api sends no per-bullet axis); nothing when none does. */
export function axisOf(text: string, spokes: { label: string }[]): string | null {
  const t = text.toLowerCase();
  let best: [string, number] | null = null;
  for (const sp of spokes) {
    const ws = sp.label.toLowerCase().split(/\s+/).filter((x) => x.length > 2).map((x) => x.replace(/(ing|ers|er|s)$/, ""));
    const n = ws.filter((x) => t.includes(x)).length;
    if (n > 0 && (!best || n > best[1])) best = [sp.label, n];
  }
  return best ? best[0] : null;
}

/** The radar's own dials, by the words a CV bullet uses for that kind of work (the api sends no per-bullet axis).
 *  Startup vs big company is about the employer, not the work, so no bullet is tagged with it. */
const DIAL_WORDS: [string, RegExp][] = [
  ["ML and AI", /\b(ml|ai|llms?|pytorch|tensorflow|models?|classifiers?|training|inference|embeddings?|machine learning|nlp|gpus?)\b/i],
  ["Infra", /\b(kubernetes|k8s|helm|docker|terraform|cloud|aws|gcp|azure|infra\w*|platforms?|ci|cd|deploy\w*|on-call|prometheus|grafana|grpc|services?|latency)\b/i],
  ["Data", /\b(data|pipelines?|sql|postgres\w*|warehouse|analytics|etl|spark|kafka|migrations?|dashboards?)\b/i],
  ["Frontend", /\b(react|typescript|javascript|css|html|ui|frontend|browser|web)\b/i],
  ["Security", /\b(security|auth\w*|vulnerabilit\w*|threat|encrypt\w*|detection)\b/i],
  ["Research", /\b(research|papers?|publish\w*|experiments?|benchmarks?)\b/i],
];

/** The dial a bullet feeds: the owner's own interest when one fits (more specific), else the radar dial whose words
 *  it uses most. */
export function dialOf(text: string, own: { label: string }[]): string | null {
  const mine = axisOf(text, own);
  if (mine) return mine;
  let best: [string, number] | null = null;
  for (const [name, re] of DIAL_WORDS) {
    const n = (text.match(new RegExp(re.source, "gi")) ?? []).length;
    if (n > 0 && (!best || n > best[1])) best = [name, n];
  }
  return best ? best[0] : null;
}

/** What we read, as the radar sees it (final-3/4 F15): how many bullets feed each dial, then each bullet beside its dial. */
function Bullets({ p }: { p: Profile }) {
  const sections = [...new Set(p.bullets.map((b) => b.section))];
  const tags = new Map(p.bullets.map((b) => [b.id, dialOf(b.text, p.own_spokes ?? [])]));
  const counts = [...tags.values()].reduce((m, t) => (t ? m.set(t, (m.get(t) ?? 0) + 1) : m), new Map<string, number>());
  return (
    <div className="paper cv-read mx-auto max-w-[80ch]">
      <p className="t-meta m-0">{p.bullets.length} bullets<Help label="what we read">Read from your CV. Each bullet is matched against job requirements on its own; the tag is the dial on your radar it speaks to.</Help></p>
      <ul className="m-0 mt-2 flex list-none flex-wrap gap-1 p-0" aria-label="Bullets per dial">
        {[...counts].sort((a, b) => b[1] - a[1]).map(([t, n]) => <li key={t} className="pill match t-label"><span className="t-data mr-1">{n}</span>{t}</li>)}
      </ul>
      {sections.map((s) => (
        <section key={s} aria-labelledby={`sec-${s}`} className="mt-4">
          <h3 id={`sec-${s}`} className="t-label m-0 border-b pb-1" style={{ borderColor: "var(--line-soft)" }}>{s}</h3>
          <ul className="m-0 mt-1 flex list-none flex-col p-0">
            {p.bullets.filter((b) => b.section === s).map((b) => { const tag = tags.get(b.id); return (
              <li key={b.id} className="cv-row">
                <span className={tag ? "pill match t-label" : "t-meta"} title={tag ? "The dial this bullet feeds" : "No dial: it still counts for matching"}>{tag ?? "–"}</span>
                <span className="t-body">{b.text}</span>
              </li>
            ); })}
          </ul>
        </section>
      ))}
    </div>
  );
}

function Aim({ p }: { p: Profile }) {
  const { api, setProfile } = useJobs();
  const [stretch, setStretch] = useState(p.stretch);
  const [cap, setCap] = useState(p.daily_cap);
  const [saved, setSaved] = useState<string>("");
  // Each field follows only its own saved value: a reply to one save must
  // not wipe a value the owner is still moving.
  useEffect(() => { setStretch(p.stretch); }, [p.stretch]);
  useEffect(() => { setCap(p.daily_cap); }, [p.daily_cap]);
  const patch = async (b: Parameters<typeof api.patchProfile>[0], what: string) => {
    setSaved("Saving…");
    try { const r = await api.patchProfile(b); setProfile(r.profile); setSaved(`${what} saved`); }
    catch (e) { setSaved(e instanceof Error ? `Not saved: ${e.message}` : "Not saved"); }
  };
  return (
    <div className="scroll flex flex-1 flex-col gap-5 p-4">
      <Dial id="stretch" label="Stretch" help={<Help label="Stretch">Stretch scales your interests: at the far end each counts double, so jobs further from your CV that match them come up. With no interest added it does nothing.</Help>} value={stretch} onChange={setStretch} onCommit={(v) => void patch({ stretch: v }, "Stretch")}
        left="Interests as set" right="Interests ×2"
        valueText={stretchText(stretch, aimOf(p).length > 0)} />
      <div className="grid grid-cols-[minmax(0,1fr)_auto] items-center gap-3">
        <span className="t-label" id="cap-label">Jobs per day</span>
        <Scrub label="Cap" suffix="" value={cap} min={1} max={30} step={1} onChange={(v) => setCap(Math.round(v))} onCommit={(v) => void patch({ daily_cap: Math.round(v) }, "Jobs per day")} />
      </div>
      <p className={saved ? "t-meta -mt-3 m-0" : "sr-only"} role="status" aria-label="Profile save status">{saved}</p>
      <Fold label="From your CV" summary={`${p.seniority} · ${p.skills.length} skills`}>
        <dl className="facts">
          <dt>Seniority</dt><dd>{p.seniority}</dd>
          <dt>Locations</dt><dd>{p.locations.join(" · ") || "not found"}</dd>
          <dt>Visa</dt><dd>{p.visa_needed ? "needs sponsorship" : "no sponsorship needed"}</dd>
          <dt>Remote</dt><dd>{p.remote_ok ? "open to remote" : "on site only"}</dd>
          {p.rules?.seniority_max && <><dt>Up to</dt><dd>{p.rules.seniority_max} roles</dd></>}
        </dl>
        <Skills skills={p.skills} />
      </Fold>
      {/* What the aim above is working against right now. */}
      <dl className="facts" aria-label="Where you stand">
        <dt>Your bar</dt><dd>{p.threshold.toFixed(2)}</dd>
        {p.fill_stats && <><dt>Open jobs</dt><dd>{p.fill_stats.open.toLocaleString()}, {p.fill_stats.passed_rules.toLocaleString()} pass your rules</dd>
        <dt>Above your bar</dt><dd>{p.fill_stats.above_bar === 0 ? "none yet" : `${p.fill_stats.above_bar} open ${p.fill_stats.above_bar === 1 ? "job" : "jobs"}`}; {p.fill_stats.picked === 0 ? "none picked for today" : `${p.fill_stats.picked} picked for today`}</dd></>}
        {p.index_version !== undefined && <><dt>Index</dt><dd>v{p.index_version}</dd></>}
      </dl>
    </div>
  );
}

/** The first dozen skills, then the rest on request: a real CV lists forty. */
function Skills({ skills }: { skills: string[] }) {
  const [all, setAll] = useState(false);
  const FIRST = 12;
  const shown = all ? skills : skills.slice(0, FIRST);
  return (
    <div>
      <span className="t-label">Skills</span>
      <ul className="m-0 mt-2 flex list-none flex-wrap gap-1 p-0" aria-label="Skills">
        {shown.map((s) => <li key={s} className="pill below t-data">{s}</li>)}
        {skills.length > FIRST && <li><button type="button" className="linkbtn t-meta h-[22px]" aria-expanded={all} onClick={() => setAll(!all)}>{all ? "Fewer" : `+${skills.length - FIRST} more`}</button></li>}
      </ul>
    </div>
  );
}

/** FileReader rather than File.text(): the latter is missing in some engines (and jsdom). */
function readText(f: File): Promise<string> {
  return new Promise((ok, fail) => { const r = new FileReader(); r.onload = () => ok(String(r.result)); r.onerror = () => fail(r.error); r.readAsText(f); });
}

/** The api's wording, or plain words for the network and size failures that have none. */
function plainUploadError(e: unknown): string {
  const m = e instanceof Error ? e.message : "";
  if (!m || /failed to fetch|networkerror|load failed/i.test(m)) return "Could not reach the server. Check your connection and retry.";
  if (/413|too large/i.test(m)) return "That file is too large. Upload just the .tex source, not a zip.";
  return m;
}
