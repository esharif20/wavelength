import { useEffect, useState } from "react";
import { useClickCue } from "../../lib/sound/useClickCue";
import { age, daysLeft, useLoad } from "../../lib/jobs";
import { STATE_LABEL, type AppState, type ApplicationRow, type MailProposals } from "../../lib/jobtypes";
import { href } from "../../lib/route";
import { CompanyMark } from "../bits/CompanyMark";
import { Help } from "../bits/Help";
import { Arrow, Back, Chevron, External } from "../shell/Icons";
import { ProfileError, SampleLine, useJobs } from "./JobRadar";

/** Board order. "new" only appears when something was put back (Undo, or moved left from Shortlist). */
const COLUMNS: AppState[] = ["new", "shortlist", "tailoring", "ready", "applied", "assessment", "interview", "skipped"];
const SOON = 3;

const when = (r: ApplicationRow) => {
  if (r.state === "applied" && r.applied_at) return `applied ${age(r.applied_at)}`;
  if (r.shortlisted_at && (r.state === "shortlist" || r.state === "tailoring" || r.state === "ready")) return `kept ${age(r.shortlisted_at)}`;
  return r.updated_at ? `moved ${age(r.updated_at)}` : "";
};
// An assessment's own deadline (from the mail) comes before the posting's closing date.
const closing = (r: ApplicationRow) => (r.state === "assessment" && r.mail?.deadline) || r.closes_at || r.event.closes_at || null;
const active = (s: AppState) => s !== "applied" && s !== "interview" && s !== "skipped"; // an assessment is active: its deadline matters

export function QueueView() {
  const { api, profile } = useJobs();
  const cue = useClickCue();
  const [rows, reloadRows, setRows] = useLoad<ApplicationRow[]>((a) => a.applications(), api);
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
    <div className="bench board" {...cue}>
      <section aria-labelledby="queue-title" className="panel min-h-0">
        <div className="panel-head">
          <h2 id="queue-title" className="t-panel">Apply queue</h2>
          <span className="ml-auto"><Help label="the queue"><span data-testid="queue-help">Jobs you keep land here and move left to right: tailor your CV, apply, then track the reply. Drag a card, or focus it and use the left and right arrow keys. Closing dates come first.</span></Help></span>
        </div>
        <SampleLine />
        {soon.length > 0 && (
          <ul className="nudge m-0 flex list-none flex-wrap items-center gap-2 p-0 px-4 py-2" aria-label="Closing soon">
            <li className="pill warn t-eyebrow">Closing soon</li>
            {soon.map((r) => (
              <li key={r.event_id}><a className={`pill t-label no-underline ${daysLeft(closing(r)!) < 0 ? "fault" : "warn"}`} href={`#card-${r.event_id}`} onClick={(e) => { e.preventDefault(); document.getElementById(`card-${r.event_id}`)?.focus(); }}>{r.event.title} · {fmtShort(daysLeft(closing(r)!))}</a></li>
            ))}
          </ul>
        )}
        <Proposals onApplied={(t) => { setSaid(t); reloadRows(); }} />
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
                          {!["shortlist", "tailoring", "ready"].includes(r.state) && <p className="t-meta m-0 mt-1 flex items-center gap-1" data-testid="next-step"><span className="pill t-label">{NEXT[r.state][0]}</span><Help label={`next step: ${NEXT[r.state][0]}`}>{NEXT[r.state][1]}</Help></p>}
                          {r.outcome && <span className={`pill t-label mt-1 ${r.outcome === "offer" ? "match" : "fault"}`}>{r.outcome === "offer" ? "Offer" : "Rejected"}</span>}
                          {r.state === "assessment" && r.mail && <MailNote m={r.mail} />}
                          {d !== null && active(r.state) && d <= SOON && <span className={`pill t-label mt-2 ${d < 0 ? "fault" : "warn"}`}>{fmtLeft(d)}</span>}
                          <div className="mt-2 flex flex-wrap items-center gap-1 [&>.btn]:whitespace-nowrap">
                            {(r.state === "shortlist" || r.state === "tailoring" || r.state === "ready") && (
                              <a className="btn t-tab no-underline" href={href("tailor", r.event_id)}>Tailor <Arrow /></a>
                            )}
                            {r.state === "ready" && (r.event.apply_url || r.event.url) && (
                              <a className="btn ghost t-tab no-underline" href={r.event.apply_url || r.event.url} target="_blank" rel="noreferrer">Apply <External /></a>
                            )}
                            <span className="ml-auto flex flex-none gap-1">
                            {left && <button type="button" className="btn icon" aria-label={`Move ${r.event.title} to ${STATE_LABEL[left]}`} onClick={() => void move(r, left)}><Back /></button>}
                            {right && <button type="button" className="btn icon" aria-label={`Move ${r.event.title} to ${STATE_LABEL[right]}`} onClick={() => void move(r, right)}><Chevron /></button>}
                          </span>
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
const NEXT: Record<string, [string, string]> = {
  shortlist: ["Tailor", "Next: tailor your CV to it."],
  tailoring: ["Finish", "Next: finish the tailoring."],
  ready: ["Apply", "Next: apply, then mark it applied."],
  applied: ["Wait", "Next: wait for a reply."],
  assessment: ["Take test", "Next: take the assessment before its deadline."],
  interview: ["Prepare", "Next: prepare for the interview."],
  skipped: ["Undo?", "Move it back if you change your mind."],
};

/** Chip form of the deadline: "3 d", "today", "closed". */
function fmtShort(d: number): string {
  return d < 0 ? "closed" : d === 0 ? "today" : `${d} d`;
}

function fmtLeft(d: number): string {
  if (d < 0) return "Closed";
  if (d === 0) return "Closes today";
  return `Closes in ${d} day${d === 1 ? "" : "s"}`;
}

/** What the recruiting mail said about an assessment: platform, deadline (or "not found"), the quoted sentence, and the link as its host. Never fetched. */
function MailNote({ m }: { m: NonNullable<ApplicationRow["mail"]> }) {
  const d = m.deadline ? daysLeft(m.deadline) : null;
  return (
    <div className="t-meta mt-1 flex flex-col gap-1" data-testid="mail-note">
      <span>{m.platform ? `${m.platform}: ` : ""}{m.deadline_found && m.deadline ? `due ${new Date(m.deadline).toLocaleDateString("en-GB", { day: "numeric", month: "short" })}${d !== null && d >= 0 && d <= 7 ? ` (${d === 0 ? "today" : `in ${d} day${d === 1 ? "" : "s"}`})` : d !== null && d < 0 ? " (passed)" : ""}` : "deadline not found"}</span>
      <span>“{m.deadline_found && m.deadline_sentence ? m.deadline_sentence : m.sentence}”</span>
      {m.link && <a href={m.link} target="_blank" rel="noreferrer noopener" referrerPolicy="no-referrer">Open on {m.link_host || new URL(m.link).host}</a>}
    </div>
  );
}

/** The panel shows this many at once so the board stays high on the page; the rest are one tap away. */
const SHOW_PROPOSALS = 2;
const WHY_PROPOSAL: Record<string, string> = {
  model: "Read by the model: check it.",
  sender: "Read by rules, but the sender isn't a known job site: check it.",
  no_match: "Not matched to one of your applications: confirming adds it as a new one.",
  outcome: "An offer or a rejection: it only counts once you confirm.",
  ambiguous: "It could be about more than one of your applications.",
  state: "Read by rules.",
};
const PROPOSAL_TEXT: Record<string, string> = { applied: "applied", assessment: "an assessment", interview: "an interview", offer: "an offer", rejected: "a rejection" };

/** What the mail suggests. Each is a change to an application that waits for the owner: Confirm applies it, Dismiss drops it. */
function Proposals({ onApplied }: { onApplied(said: string): void }) {
  const { api } = useJobs();
  const [data, , , setData] = useLoadMail();
  const [err, setErr] = useState<string | null>(null);
  const [pick, setPick] = useState<Record<string, string>>({});
  const [more, setMore] = useState(false);
  if (!data || (data.proposals.length === 0 && data.unsettled.length === 0)) return null;
  const act = async (id: string, what: "confirm" | "dismiss", text: string) => {
    setErr(null);
    try {
      await (what === "confirm" ? api.confirmProposal(id, pick[id]) : api.dismissProposal(id));
      setData({ ...data, proposals: data.proposals.filter((p) => p.id !== id) });
      onApplied(text);
    } catch (e) { setErr(e instanceof Error ? e.message : "Couldn't do that."); }
  };
  return (
    <section aria-label="From your mail" className="flex flex-col gap-2 border-b px-4 py-3" style={{ borderColor: "var(--line-soft)" }}>
      <span className="t-eyebrow">From your mail<Help label="mail suggestions">Your mail suggests these. Nothing changes until you confirm.</Help></span>
      <ul className="m-0 flex list-none flex-col gap-3 p-0" aria-label="Suggestions from your mail">
        {(more ? data.proposals : data.proposals.slice(0, SHOW_PROPOSALS)).map((p) => (
          <li key={p.id} className="flex flex-wrap items-center justify-between gap-x-4 gap-y-1">
            <div className="flex min-w-[min(260px,100%)] flex-1 flex-col gap-0.5">
            <span className="t-body"><strong>{p.company || p.sender_domain}</strong>{p.role ? `, ${p.role}` : ""}: looks like {PROPOSAL_TEXT[p.label] ?? p.label}{p.platform ? ` (${p.platform})` : ""} <span className="t-meta inline-flex items-center gap-2 align-middle">
              {p.deadline_found !== false && p.deadline ? <span className="pill warn t-label">{new Date(p.deadline).toLocaleDateString("en-GB", { day: "numeric", month: "short" })}</span> : p.deadline_found === false ? <span className="pill below t-eyebrow">No deadline</span> : null}
              <Help label="this suggestion"><span className="flex flex-col gap-1"><span>“{p.sentence}”</span><span>{WHY_PROPOSAL[p.reason ?? ""] ?? (p.by === "model" ? WHY_PROPOSAL.model : "Read by rules.")}</span>{p.link && <a href={p.link} target="_blank" rel="noreferrer noopener" referrerPolicy="no-referrer">Open on {p.link_host || new URL(p.link).host}</a>}</span></Help>
            </span></span>

            </div>
            <div className="flex min-w-0 max-w-full flex-wrap items-center gap-2">
            {p.reason === "ambiguous" && (p.candidates?.length ?? 0) > 0 && (
              <label className="t-meta flex min-w-0 flex-wrap items-center gap-2">Which application?
                <select className="field" style={{ width: "auto", maxWidth: "min(280px, 100%)" }} value={pick[p.id] ?? ""} onChange={(e) => setPick({ ...pick, [p.id]: e.target.value })} aria-label={`Which application is the ${p.company || "mail"} suggestion about`}>
                  <option value="">Choose one</option>
                  {p.candidates!.map((c) => <option key={c.id} value={c.id}>{c.company}, {c.title} ({STATE_LABEL[c.state as AppState] ?? c.state})</option>)}
                </select>
              </label>
            )}
            <span className="flex gap-2">
              <button type="button" className="btn t-tab" disabled={p.reason === "ambiguous" && !pick[p.id]} onClick={() => void act(p.id, "confirm", `Confirmed: ${p.company || p.role} is ${PROPOSAL_TEXT[p.label] ?? p.label}.`)}>Confirm</button>
              <button type="button" className="btn ghost t-tab" onClick={() => void act(p.id, "dismiss", "Dismissed.")}>Dismiss</button>
            </span>
            </div>
          </li>
        ))}
      </ul>
      {data.proposals.length > SHOW_PROPOSALS && (
        <button type="button" className="linkbtn t-meta self-start" aria-expanded={more} onClick={() => setMore(!more)}>
          {more ? "Show fewer" : `${data.proposals.length - SHOW_PROPOSALS} more ${data.proposals.length - SHOW_PROPOSALS === 1 ? "suggestion" : "suggestions"}`}</button>
      )}
      {data.unsettled.length > 0 && <p className="t-meta m-0" aria-live="polite" title={`${[...new Set(data.unsettled.map((u) => u.reason.replace(/_/g, " ")))].join(", ")}. Kept as a count only.`}>{data.unsettled.length} unread</p>}
      {err && <p role="alert" className="t-meta m-0 text-fault">{err}</p>}
    </section>
  );
}

/** GET /mail/proposals once; an api without it (or a sandbox) simply shows nothing. */
function useLoadMail(): [MailProposals | null, void, void, (d: MailProposals) => void] {
  const { api } = useJobs();
  const [d, setD] = useState<MailProposals | null>(null);
  useEffect(() => { let off = false; api.mailProposals().then((x) => { if (!off) setD(x); }, () => {}); return () => { off = true; }; }, [api]);
  return [d, undefined, undefined, setD];
}
