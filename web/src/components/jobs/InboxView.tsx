import { useEffect, useMemo, useRef, useState } from "react";
import { age, daysLeft, useLoad } from "../../lib/jobs";
import { partName, SKIP_LABEL, STATE_LABEL, type Bullet, type Inbox, type InboxItem, type SkipReason } from "../../lib/jobtypes";
import { href } from "../../lib/route";
import { Figure, Segment } from "../bits";
import { Arrow, Check, Close, External, Plus } from "../shell/Icons";
import { IsoGrid, Panel } from "../shell/Panel";
import { ProfileError, SampleLine, useJobs } from "./JobRadar";

const WITHIN = { "24h": 24, "3d": 72, "7d": 168 } as const;
type Within = keyof typeof WITHIN;
const WITHIN_LABEL: Record<Within, string> = { "24h": "24 h", "3d": "3 days", "7d": "7 days" };

/** One plain line: how far over the bar, and what carried it. */
export function whyLine(it: InboxItem): string {
  const c = it.contributions;
  const over = it.score - it.threshold;
  const head = over >= 0 ? `Matched ${it.score.toFixed(2)} ≥ bar ${it.threshold.toFixed(2)}` : `${it.score.toFixed(2)}, ${Math.abs(over).toFixed(2)} under the bar`;
  const said: Record<string, string> = { cv: "your CV", base: "your CV", target: "target role" };
  const base = ["cv", "target", "base"].filter((k) => k in c).map((k) => `${said[k]} ${c[k].toFixed(2)}`);
  const dial = Object.entries(c).filter(([k]) => !["cv", "target", "base"].includes(k)).sort((a, b) => Math.abs(b[1]) - Math.abs(a[1]))[0];
  const tail = dial && Math.abs(dial[1]) >= 0.005 ? `; ${partName(dial[0])} ${dial[1] >= 0 ? "+" : "−"}${Math.abs(dial[1]).toFixed(2)}` : "";
  return `${head}: ${base.join(", ")}${tail}.`;
}

/** Requirements met: those whose best CV bullet scores at least 0.6. */
const metCount = (it: InboxItem) => (it.requirement_fit ?? []).filter((f) => f.score >= 0.6).length;

export function InboxView() {
  const { api, profile } = useJobs();
  const [within, setWithin] = useState<Within>("7d");
  const [inbox, reload, setInbox] = useLoad<Inbox>((a) => a.inbox(within), api, within);
  const [sel, setSel] = useState<string | null>(null);
  const [said, setSaid] = useState<{ text: string; undo?: () => void } | null>(null);
  const [paste, setPaste] = useState(false);
  const [fold, setFold] = useState(false);
  const [busy, setBusy] = useState<string | null>(null);
  const [err, setErr] = useState<string | null>(null);

  const cut = Date.now() - WITHIN[within] * 3600e3;
  const inWindow = (it: InboxItem) => Date.parse(it.event.published_at) >= cut;
  const data = inbox.state === "ready" ? inbox.data : null;
  const top = useMemo(() => data?.top.filter(inWindow) ?? [], [data, within]); // eslint-disable-line react-hooks/exhaustive-deps
  const below = useMemo(() => data?.below.items.filter(inWindow) ?? [], [data, within]); // eslint-disable-line react-hooks/exhaustive-deps
  const all = [...top, ...below];
  const current = all.find((x) => x.event_id === sel) ?? top[0] ?? null;
  const bullets = profile.state === "ready" ? profile.data.bullets : [];
  const cap = profile.state === "ready" ? profile.data.daily_cap : 8;

  const act = async (it: InboxItem, state: "shortlist" | "skipped" | "new", reason?: SkipReason) => {
    if (!data) return;
    setBusy(it.event_id); setErr(null);
    try {
      const a = await api.setApplication(it.event_id, { state, ...(reason ? { skip_reason: reason } : {}) });
      const patch = (xs: InboxItem[]) => xs.map((x) => (x.event_id === it.event_id ? { ...x, application: a } : x));
      if (state === "skipped") {
        // Skipped jobs leave the list at once; Undo puts them back where they were.
        setInbox({ top: data.top.filter((x) => x.event_id !== it.event_id), below: { count: data.below.count, items: data.below.items.filter((x) => x.event_id !== it.event_id) } });
        setSaid({ text: `Skipped ${it.event.title}: ${SKIP_LABEL[reason ?? "other"]}.`, undo: () => void act(it, "new") });
        if (sel === it.event_id) setSel(null);
      } else if (state === "new") {
        setSaid({ text: `${it.event.title} is back in your inbox.` });
        reload();
      } else {
        setInbox({ top: patch(data.top), below: { count: data.below.count, items: patch(data.below.items) } });
        setSaid({ text: `Kept ${it.event.title}. Tailored bullets are being written for it.` });
      }
    } catch (e) {
      setErr(e instanceof Error ? e.message : "That didn't save.");
    } finally { setBusy(null); }
  };

  if (profile.state === "error") return <ProfileError load={profile} />;

  return (
    <div className="bench no-dock jobs">
      <Panel area="a-list" title="Today" titleId="today-title">
        <SampleLine />
        <div className="scroll flex flex-1 flex-col gap-5 p-4">
          <div className="flex flex-col gap-2">
            <span className="t-label" id="within-label">Posted within</span>
            <Segment label="Posted within" value={within} onChange={(v) => setWithin(v as Within)}
              items={(Object.keys(WITHIN) as Within[]).map((w) => ({ value: w, label: WITHIN_LABEL[w] }))} />
          </div>
          {data && (
            <p className="t-body m-0" aria-live="polite">
              <strong className="t-num text-ink-strong">{top.length}</strong> picked for you, up to {cap} a day.
              {below.length > 0 && <> <span className="t-num">{below.length}</span> more below the line.</>}
            </p>
          )}
          <button type="button" className="btn t-tab self-start" onClick={() => setPaste(true)}><Plus />Paste a job</button>
          {profile.state === "ready" && (
            <div className="border-t pt-4" style={{ borderColor: "var(--line-soft)" }}>
              <span className="t-label">Matching</span>
              <p className="t-meta m-0 mt-1">
                Your CV, {Math.round(profile.data.stretch * 100)}% stretched toward {profile.data.target_role || "no target role"}.{" "}
                <a href={href("profile")}>Change</a>
              </p>
            </div>
          )}
        </div>
      </Panel>

      <section aria-label="Inbox" className="panel a-stage relative overflow-hidden">
        <div className="relative flex min-h-0 flex-1 flex-col bg-stage">
          <IsoGrid />
          <div className="scroll relative z-[1] flex-1 p-4">
            <p role="status" className="t-meta m-0 mb-3 min-h-[20px]">
              {said && <>{said.text} {said.undo && <button type="button" className="linkbtn" onClick={() => { const u = said.undo!; setSaid(null); u(); }}>Undo</button>}</>}
            </p>
            {err && <p role="alert" className="t-meta m-0 mb-3 text-fault">{err}</p>}
            {inbox.state === "loading" && <p className="t-meta">Loading your inbox.</p>}
            {inbox.state === "error" && <p role="alert" className="t-body text-fault">Couldn't load the inbox: {inbox.message}</p>}
            {data && top.length === 0 && (
              <div className="paper max-w-[60ch]">
                <h3 className="t-object m-0">Nothing new {within === "24h" ? "today" : `in the last ${WITHIN_LABEL[within]}`}</h3>
                <p className="t-lede mb-0">Widen the window, raise the stretch on your profile, or paste a job you found yourself.</p>
              </div>
            )}
            <ol className="cards m-0 list-none p-0" aria-label="Picked for you">
              {top.map((it) => (
                <li key={it.event_id}>
                  <JobCard it={it} on={current?.event_id === it.event_id} busy={busy === it.event_id} onSelect={() => setSel(it.event_id)}
                    onKeep={() => void act(it, "shortlist")} onSkip={(r) => void act(it, "skipped", r)} />
                </li>
              ))}
            </ol>
            {below.length > 0 && (
              <div className="mt-6">
                <button type="button" className="group-toggle t-tab" aria-expanded={fold} aria-controls="below-line" onClick={() => setFold(!fold)}>
                  <span aria-hidden="true" className={`inline-block transition-transform ${fold ? "rotate-90" : ""}`}>›</span> Below the line ({below.length})
                </button>
                {fold && (
                  <ul id="below-line" className="m-0 mt-2 list-none border bg-panel p-0" style={{ borderColor: "var(--line)" }}>
                    {below.map((it) => (
                      <li key={it.event_id} className="border-b last:border-b-0" style={{ borderColor: "var(--line-soft)" }}>
                        <button type="button" aria-pressed={current?.event_id === it.event_id} onClick={() => setSel(it.event_id)}
                          className={`delivery-row grid w-full grid-cols-[minmax(0,1fr)_auto] gap-x-3 border-0 px-4 py-2 text-left ${current?.event_id === it.event_id ? "is-on" : ""}`}>
                          <span className="t-body truncate text-ink-strong">{it.event.title}</span>
                          <span className="t-data">{it.score.toFixed(2)}</span>
                          <span className="t-meta truncate">{it.event.company?.name} · {age(it.event.published_at)}</span>
                          <span className="t-meta">{it.score >= it.threshold ? "over the daily cap" : "below the bar"}</span>
                        </button>
                      </li>
                    ))}
                  </ul>
                )}
              </div>
            )}
          </div>
        </div>
      </section>

      <Panel area="a-details" title="Why this job" titleId="why-job-title">
        {current ? <JobDetails it={current} bullets={bullets} busy={busy === current.event_id} onKeep={() => void act(current, "shortlist")} />
          : <p className="t-meta m-0 p-4">{inbox.state === "loading" ? "Loading." : "Pick a job to see why it matched."}</p>}
      </Panel>

      {paste && <PasteDialog onClose={(added) => { setPaste(false); if (added) { setSaid({ text: `Added ${added}. It is scored like any other job.` }); reload(); } }} />}
    </div>
  );
}

function JobCard({ it, on, busy, onSelect, onKeep, onSkip }: {
  it: InboxItem; on: boolean; busy: boolean; onSelect(): void; onKeep(): void; onSkip(r: SkipReason): void;
}) {
  const [skipping, setSkipping] = useState(false);
  const fits = it.requirement_fit ?? [];
  const kept = it.application && it.application.state !== "new" && it.application.state !== "skipped";
  const closes = it.event.closes_at ? daysLeft(it.event.closes_at) : null;
  return (
    <article className={`jobcard ${on ? "is-on" : ""}`} aria-labelledby={`job-${it.event_id}`}>
      <p className="t-meta m-0 flex flex-wrap gap-x-2">
        <span className="font-semibold text-ink">{it.event.company?.name ?? "Unknown company"}</span>
        <span>{it.event.location?.raw}{it.event.remote && it.event.remote !== "unknown" ? ` · ${it.event.remote}` : ""}</span>
        <span>{age(it.event.published_at)}</span>
      </p>
      <h3 className="m-0 mt-1">
        <button id={`job-${it.event_id}`} type="button" className="jobtitle t-object t-item" aria-pressed={on} onClick={onSelect}>{it.event.title}</button>
      </h3>
      <div className="mt-2 flex flex-wrap items-center gap-2">
        <span className="t-data text-[19px] text-match-text"><Figure value={it.score} /></span>
        {kept && <span className="pill match t-label"><Check size={12} />{it.application!.state === "shortlist" ? "Kept" : STATE_LABEL[it.application!.state]}</span>}
        {closes !== null && closes <= 3 && <span className="pill warn t-label">{closes <= 0 ? "Closes today" : `Closes in ${closes} day${closes === 1 ? "" : "s"}`}</span>}
      </div>
      <p className="t-meta m-0 mt-1">{whyLine(it)}</p>
      {fits.length > 0 && (
        <p className="t-meta m-0 mt-2 flex items-center gap-2">
          <span className="fitbar" aria-hidden="true">{fits.map((f, i) => <span key={i} className={f.score >= 0.6 ? "is-met" : ""} />)}</span>
          {metCount(it)} of {fits.length} requirements met by your bullets
        </p>
      )}
      <div className="mt-3 flex flex-wrap items-center gap-2">
        {kept ? (
          <a className="btn t-tab no-underline" href={href("tailor", it.event_id)}>Tailor <Arrow /></a>
        ) : (
          <button type="button" className="btn primary t-tab" onClick={onKeep} disabled={busy}><Check />Keep</button>
        )}
        {!skipping ? (
          <button type="button" className="btn ghost t-tab" onClick={() => setSkipping(true)} disabled={busy} aria-expanded={false}>Skip</button>
        ) : (
          <div role="group" aria-label={`Why skip ${it.event.title}?`} className="flex flex-wrap items-center gap-1">
            <span className="t-meta mr-1">Why?</span>
            {(Object.keys(SKIP_LABEL) as SkipReason[]).map((r) => (
              <button key={r} type="button" className="chip t-tab" onClick={() => onSkip(r)} disabled={busy}>{SKIP_LABEL[r]}</button>
            ))}
            <button type="button" className="btn icon" aria-label="Don't skip" onClick={() => setSkipping(false)}><Close /></button>
          </div>
        )}
      </div>
    </article>
  );
}

function JobDetails({ it, bullets, busy, onKeep }: { it: InboxItem; bullets: Bullet[]; busy: boolean; onKeep(): void }) {
  const parts = Object.entries(it.contributions).sort((a, b) => Math.abs(b[1]) - Math.abs(a[1]));
  const max = Math.max(0.05, ...parts.map(([, v]) => Math.abs(v)));
  const byId = new Map(bullets.map((b) => [b.id, b.text]));
  const e = it.event;
  const kept = it.application && it.application.state !== "new" && it.application.state !== "skipped";
  return (
    <div key={it.event_id} className="scroll swap-in flex-1 p-4">
      <h3 className="t-object t-item clamp-4 m-0">{e.title}</h3>
      <p className="t-meta m-0 mt-1">{e.company?.name} · {e.location?.raw}</p>
      <dl className="facts mt-3">
        <dt>Level</dt><dd>{e.seniority ?? "unknown"}</dd>
        <dt>Where</dt><dd>{e.remote ?? "unknown"}</dd>
        {e.salary && <><dt>Salary</dt><dd>{fmtSalary(e.salary)}</dd></>}
        <dt>Visa</dt><dd>{e.sponsor === true ? "sponsor licence" : e.sponsor === false ? "no sponsor licence" : "not known"}</dd>
        {e.closes_at && <><dt>Closes</dt><dd>{new Date(e.closes_at).toLocaleDateString("en-GB", { day: "numeric", month: "short" })}</dd></>}
      </dl>
      <h4 className="t-label m-0 mt-4">Score {it.score.toFixed(3)}</h4>
      <ul className="m-0 mt-2 flex list-none flex-col gap-2 p-0" aria-label="Score parts">
        {parts.map(([k, v]) => (
          <li key={k} className="grid grid-cols-[minmax(0,1fr)_auto] gap-x-2">
            <span className="t-body">{partName(k)}</span>
            <span className="t-data">{v >= 0 ? "+" : "−"}{Math.abs(v).toFixed(3)}</span>
            <span className="col-span-2 mt-1 block h-[4px] bg-tint" aria-hidden="true">
              <span className="block h-full" style={{ width: `${(Math.abs(v) / max) * 100}%`, background: v >= 0 ? "var(--active)" : "var(--ink-faint)" }} />
            </span>
          </li>
        ))}
      </ul>
      {(it.requirement_fit ?? []).length > 0 && (
        <>
          <h4 className="t-label m-0 mt-5">Requirements ↔ your bullets</h4>
          <ul className="m-0 mt-2 flex list-none flex-col gap-3 p-0" aria-label="Requirement fit">
            {it.requirement_fit!.map((f, i) => (
              <li key={i} className="border-l-2 pl-3" style={{ borderColor: f.score >= 0.6 ? "var(--match)" : "var(--line-mid)" }}>
                <p className="t-body m-0 font-semibold text-ink-strong">{f.requirement} <span className="t-data font-normal">{f.score.toFixed(2)}</span></p>
                <p className="t-meta m-0">{byId.get(f.bullet_id) ?? "No bullet matched."}</p>
              </li>
            ))}
          </ul>
        </>
      )}
      <div className="mt-5 flex flex-wrap gap-2">
        {kept ? <a className="btn primary t-tab no-underline" href={href("tailor", it.event_id)}>Tailor your CV <Arrow /></a>
          : <button type="button" className="btn primary t-tab" onClick={onKeep} disabled={busy}><Check />Keep</button>}
        {(e.apply_url || e.url) && <a className="btn t-tab no-underline" href={e.apply_url || e.url} target="_blank" rel="noreferrer">Open posting <External /></a>}
      </div>
    </div>
  );
}

function fmtSalary(s: NonNullable<InboxItem["event"]["salary"]>): string {
  const k = (n?: number) => (n ? `${s.currency === "GBP" || !s.currency ? "£" : ""}${Math.round(n / 1000)}k` : "");
  return [k(s.min), k(s.max)].filter(Boolean).join(" to ") || "not stated";
}

/** A small modal: focus goes in, Escape and Cancel close it, focus returns to the opener. */
function PasteDialog({ onClose }: { onClose(added?: string): void }) {
  const { api } = useJobs();
  const first = useRef<HTMLInputElement>(null);
  const opener = useRef<Element | null>(document.activeElement);
  const [f, setF] = useState({ title: "", company: "", url: "", text: "" });
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string | null>(null);
  useEffect(() => {
    first.current?.focus();
    const back = opener.current;
    return () => { (back as HTMLElement | null)?.focus?.(); };
  }, []);
  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!f.title.trim() || !f.company.trim() || f.text.trim().length < 40) { setErr("Add a title, the company and the posting text (at least a few lines)."); return; }
    setBusy(true); setErr(null);
    try {
      await api.paste({ title: f.title.trim(), company: f.company.trim(), text: f.text.trim(), ...(f.url.trim() ? { url: f.url.trim() } : {}) });
      onClose(f.title.trim());
    } catch (x) { setErr(x instanceof Error ? x.message : "Couldn't add it."); setBusy(false); }
  };
  return (
    <div className="scrim" onMouseDown={(e) => { if (e.target === e.currentTarget) onClose(); }}>
      <div role="dialog" aria-modal="true" aria-labelledby="paste-title" className="modal" onKeyDown={(e) => { if (e.key === "Escape") onClose(); }}>
        <div className="panel-head"><h2 id="paste-title" className="t-panel">Paste a job</h2></div>
        <form className="flex flex-col gap-3 p-4" onSubmit={submit}>
          <label className="flex flex-col gap-1"><span className="t-label">Job title</span><input ref={first} className="field" value={f.title} onChange={(e) => setF({ ...f, title: e.target.value })} /></label>
          <label className="flex flex-col gap-1"><span className="t-label">Company</span><input className="field" value={f.company} onChange={(e) => setF({ ...f, company: e.target.value })} /></label>
          <label className="flex flex-col gap-1"><span className="t-label">Link (optional)</span><input className="field" type="url" value={f.url} onChange={(e) => setF({ ...f, url: e.target.value })} /></label>
          <label className="flex flex-col gap-1"><span className="t-label">Posting text</span>
            <textarea className="field min-h-[160px]" value={f.text} onChange={(e) => setF({ ...f, text: e.target.value })} /></label>
          <p className="t-meta m-0">The posting is cleaned and checked for hidden text before it is scored.</p>
          {err && <p role="alert" className="t-meta m-0 text-fault">{err}</p>}
          <div className="flex justify-end gap-2">
            <button type="button" className="btn ghost t-tab" onClick={() => onClose()}>Cancel</button>
            <button type="submit" className="btn primary t-tab" disabled={busy}>{busy ? "Adding…" : "Add job"}</button>
          </div>
        </form>
      </div>
    </div>
  );
}
