import { useState } from "react";
import { age, daysLeft, useLoad } from "../../lib/jobs";
import { STATE_LABEL, type AppState, type ApplicationRow } from "../../lib/jobtypes";
import { href } from "../../lib/route";
import { CompanyMark } from "../bits/CompanyMark";
import { Arrow, Back, Chevron, External } from "../shell/Icons";
import { ProfileError, SampleLine, useJobs } from "./JobRadar";

/** Board order. "new" only appears when something was put back (Undo, or moved left from Shortlist). */
const COLUMNS: AppState[] = ["new", "shortlist", "tailoring", "ready", "applied", "interview", "skipped"];
const SOON = 3;

const when = (r: ApplicationRow) => {
  if (r.state === "applied" && r.applied_at) return `applied ${age(r.applied_at)}`;
  if (r.shortlisted_at && (r.state === "shortlist" || r.state === "tailoring" || r.state === "ready")) return `kept ${age(r.shortlisted_at)}`;
  return r.updated_at ? `moved ${age(r.updated_at)}` : "";
};
const closing = (r: ApplicationRow) => r.closes_at ?? r.event.closes_at ?? null;
const active = (s: AppState) => s !== "applied" && s !== "interview" && s !== "skipped";

export function QueueView() {
  const { api, profile } = useJobs();
  const [rows, , setRows] = useLoad<ApplicationRow[]>((a) => a.applications(), api);
  const [said, setSaid] = useState("");
  const [err, setErr] = useState<string | null>(null);
  const [drag, setDrag] = useState<string | null>(null);
  const [over, setOver] = useState<AppState | null>(null);

  if (profile.state === "error") return <ProfileError load={profile} />;
  const list = rows.state === "ready" ? rows.data : [];
  const cols = COLUMNS.filter((c) => c !== "new" || list.some((r) => r.state === "new"));

  const move = async (r: ApplicationRow, to: AppState, focusAfter = false) => {
    if (r.state === to) return;
    const before = list;
    // Optimistic: the card moves now; a failed POST puts it back and says so.
    setRows(list.map((x) => (x.event_id === r.event_id ? { ...x, state: to, updated_at: new Date().toISOString() } : x)));
    setErr(null);
    try {
      const a = await api.setApplication(r.event_id, to === "skipped" ? { state: to, skip_reason: "other" } : { state: to });
      setRows(before.map((x) => (x.event_id === r.event_id ? { ...x, ...a } : x)));
      setSaid(`Moved ${r.event.title} to ${STATE_LABEL[to]}.`);
      if (focusAfter) requestAnimationFrame(() => document.getElementById(`card-${r.event_id}`)?.focus());
    } catch (e) {
      setRows(before);
      setErr(`Couldn't move ${r.event.title}: ${e instanceof Error ? e.message : "request failed"}.`);
    }
  };
  const step = (r: ApplicationRow, d: -1 | 1) => {
    const i = cols.indexOf(r.state) + d;
    if (i >= 0 && i < cols.length) void move(r, cols[i], true);
  };

  const soon = list.filter((r) => active(r.state) && closing(r) && daysLeft(closing(r)!) <= SOON)
    .sort((a, b) => Date.parse(closing(a)!) - Date.parse(closing(b)!));

  return (
    <div className="bench board">
      <section aria-labelledby="queue-title" className="panel min-h-0">
        <div className="panel-head">
          <h2 id="queue-title" className="t-panel">Apply queue</h2>
          <p className="t-meta m-0 ml-auto hide-phone">Drag a card, or focus it and use the left and right arrow keys.</p>
        </div>
        <p className="t-meta m-0 px-4 py-2" data-testid="queue-help">Jobs you keep land here and move left to right: tailor your CV, apply, then track the reply. Closing dates come first.</p>
        <SampleLine />
        {soon.length > 0 && (
          <p className="nudge t-body m-0">
            <span className="pill warn t-label mr-2">Closing soon</span>
            {soon.map((r, i) => (
              <span key={r.event_id}>{i > 0 && ", "}<a href={`#card-${r.event_id}`} onClick={(e) => { e.preventDefault(); document.getElementById(`card-${r.event_id}`)?.focus(); }}>{r.event.title}</a>, {fmtLeft(daysLeft(closing(r)!)).replace(/^C/, "c")}</span>
            ))}
          </p>
        )}
        <p role="status" className="sr-only">{said}</p>
        {err && <p role="alert" className="t-meta m-0 px-4 py-2 text-fault">{err}</p>}
        {rows.state === "loading" && <p className="t-meta m-0 p-4">Loading your queue.</p>}
        {rows.state === "error" && <p role="alert" className="t-body m-0 p-4 text-fault">Couldn't load the queue: {rows.message}</p>}
        {rows.state === "ready" && list.length === 0 && (
          <p className="t-body m-0 p-4">Nothing queued yet. Open your <a href={href("jobs")}>inbox</a>, press Keep on a job you want, and it lands in Shortlist.</p>
        )}
        <div className={`columns scroll flex-1 ${drag ? "is-dragging" : ""}`}>
          {cols.map((c) => {
            const here = list.filter((r) => r.state === c).sort((a, b) => (Date.parse(closing(a) ?? "9999") - Date.parse(closing(b) ?? "9999")) || (b.updated_at ?? "").localeCompare(a.updated_at ?? ""));
            return (
              <section key={c} aria-labelledby={`col-${c}`} className={`column ${over === c ? "is-over" : ""} ${here.length === 0 ? "col-empty" : ""}`}
                onDragOver={(e) => { if (drag) { e.preventDefault(); setOver(c); } }} onDragLeave={() => setOver((o) => (o === c ? null : o))}
                onDrop={(e) => { e.preventDefault(); setOver(null); const r = list.find((x) => x.event_id === drag); setDrag(null); if (r) void move(r, c); }}>
                <h3 id={`col-${c}`} className="column-head t-tab m-0">{STATE_LABEL[c]} <span className="t-data text-soft">{here.length}</span></h3>
                <ul className="m-0 flex list-none flex-col gap-2 p-2">
                  {here.map((r) => {
                    const i = cols.indexOf(r.state);
                    const left = cols[i - 1], right = cols[i + 1];
                    const cl = closing(r);
                    const d = cl ? daysLeft(cl) : null;
                    return (
                      <li key={r.event_id}>
                        <article id={`card-${r.event_id}`} tabIndex={0} draggable aria-labelledby={`t-${r.event_id}`} aria-describedby="queue-keys"
                          className={`qcard ${drag === r.event_id ? "is-drag" : ""}`}
                          onDragStart={(e) => { setDrag(r.event_id); try { e.dataTransfer.setData("text/plain", r.event_id); e.dataTransfer.effectAllowed = "move"; } catch { /* jsdom */ } }}
                          onDragEnd={() => { setDrag(null); setOver(null); }}
                          onKeyDown={(e) => {
                            if (e.target !== e.currentTarget) return;
                            if (e.key === "ArrowRight") { e.preventDefault(); step(r, 1); }
                            if (e.key === "ArrowLeft") { e.preventDefault(); step(r, -1); }
                          }}>
                          <p className="t-meta m-0 flex items-center gap-2"><CompanyMark name={r.event.company?.name ?? "?"} logo={r.event.company?.logo} size={20} />{r.event.company?.name}</p>
                          <h4 id={`t-${r.event_id}`} className="t-body m-0 font-semibold text-ink-strong">{r.event.title}</h4>
                          <p className="t-meta m-0 mt-1">{when(r)}{r.state === "skipped" && r.skip_reason ? ` · ${r.skip_reason.replace("_", " ")}` : ""}</p>
                          <p className="t-meta m-0 mt-1 text-ink" data-testid="next-step">{NEXT[r.state]}</p>
                          {d !== null && active(r.state) && d <= SOON && <span className={`pill t-label mt-2 ${d < 0 ? "fault" : "warn"}`}>{fmtLeft(d)}</span>}
                          <div className="mt-2 flex flex-nowrap items-center gap-1 [&>.btn]:whitespace-nowrap">
                            {(r.state === "shortlist" || r.state === "tailoring" || r.state === "ready") && (
                              <a className="btn t-tab no-underline" href={href("tailor", r.event_id)}>Tailor <Arrow /></a>
                            )}
                            {r.state === "ready" && (r.event.apply_url || r.event.url) && (
                              <a className="btn ghost t-tab no-underline" href={r.event.apply_url || r.event.url} target="_blank" rel="noreferrer">Apply <External /></a>
                            )}
                            <span className="ml-auto" />
                            {left && <button type="button" className="btn icon" aria-label={`Move ${r.event.title} to ${STATE_LABEL[left]}`} onClick={() => void move(r, left)}><Back /></button>}
                            {right && <button type="button" className="btn icon" aria-label={`Move ${r.event.title} to ${STATE_LABEL[right]}`} onClick={() => void move(r, right)}><Chevron /></button>}
                          </div>
                        </article>
                      </li>
                    );
                  })}
                </ul>
              </section>
            );
          })}
        </div>
        <p id="queue-keys" className="sr-only">Left and right arrow keys move it to the previous or next column.</p>
      </section>
    </div>
  );
}

/** What to do next from each column, so a card says where it is going. */
const NEXT: Record<string, string> = {
  shortlist: "Next: tailor your CV to it.",
  tailoring: "Next: finish the tailoring.",
  ready: "Next: apply, then mark it applied.",
  applied: "Next: wait for a reply.",
  interview: "Next: prepare for the interview.",
  skipped: "Move it back if you change your mind.",
};

function fmtLeft(d: number): string {
  if (d < 0) return "Closed";
  if (d === 0) return "Closes today";
  return `Closes in ${d} day${d === 1 ? "" : "s"}`;
}
