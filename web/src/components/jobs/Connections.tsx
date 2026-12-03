import { useEffect, useState, type ReactNode } from "react";
import { GmailAccounts } from "./GmailAccounts";
import { LinkedInAlerts } from "../linkedin/LinkedInAlerts";
import { useJobs } from "./JobRadar";
import { Help } from "../bits/Help";

type Status = { text: string; on: boolean | null };

/**
 * JR-62: everything that feeds or reads from Wavelength in one place, each with a live status and one button to set up.
 * No new auth: every row uses a token or link the app already makes. Statuses come from what the api already returns:
 * LinkedIn alerts from the inbox's "from LinkedIn" list, the Docs template from the cover kit, the calendar feed from
 * the profile's calendar_active and last_fetched_at (JR-69).
 */
export function Connections({ calendar }: { calendar: ReactNode }) {
  const { api, profile } = useJobs();
  const [open, setOpen] = useState<"gmail" | "linkedin" | "calendar" | "docs" | null>(null);
  const [received, setReceived] = useState<number | null>(null);
  const [doc, setDoc] = useState<string | null>(null);
  const [accts, setAccts] = useState<unknown[] | null>(null);
  useEffect(() => {
    let off = false;
    api.inbox().then((i) => { if (!off) setReceived(((i as { from_linkedin?: { items?: unknown[] } }).from_linkedin?.items ?? []).length); }, () => { if (!off) setReceived(0); });
    api.emailAccounts().then((a) => { if (!off) setAccts(a.accounts); }, () => { if (!off) setAccts([]); });
    api.coverKit().then((k) => { if (!off) setDoc(k.doc_template ?? ""); }, () => { if (!off) setDoc(""); });
    return () => { off = true; };
  }, [api]);
  const p = profile.state === "ready" ? profile.data : null;
  const cal = { active: !!p?.calendar_active, last: p?.last_fetched_at ? ago(p.last_fetched_at) : "" };
  const rows: { id: "gmail" | "linkedin" | "calendar" | "docs"; name: string; what: string; status: Status; button: string }[] = [
    { id: "gmail", name: "Gmail accounts", what: "Recruiting mail (applications, assessments, interviews) from up to three Gmail accounts.",
      status: accts === null ? { text: "checking…", on: null } : accts.length ? { text: `${accts.length} ${accts.length === 1 ? "account" : "accounts"}`, on: true } : { text: "none yet", on: false }, button: "Set up Gmail accounts" },
    { id: "linkedin", name: "LinkedIn alerts", what: "A small Gmail script forwards your LinkedIn job alerts here.",
      status: received === null ? { text: "checking…", on: null } : received > 0 ? { text: `active: ${received} ${received === 1 ? "job" : "jobs"} received`, on: true } : { text: "nothing received yet", on: false }, button: "Set up the Gmail script" },
    { id: "calendar", name: "Calendar feed", what: "Closing dates and interviews in your calendar app.",
      status: cal.active ? { text: cal.last ? `active: last fetched ${cal.last}` : "active: not fetched yet", on: true } : { text: "off", on: false }, button: "Set up the calendar link" },
    { id: "docs", name: "Docs template", what: "A Google Doc your cover letters are filled into.",
      status: doc === null ? { text: "checking…", on: null } : doc ? { text: "active", on: true } : { text: "not set", on: false }, button: "Set the template" },
  ];
  const on = rows.filter((r) => r.status.on).length;
  // One line per connection: name, "?" for what it is, status, and the set-up button (its full name stays the
  // accessible name; the visible word is short so the row fits the CV column).
  return (
    <section aria-label="Connections" className="flex flex-col gap-1 border-t pt-3" style={{ borderColor: "var(--line-soft)" }}>
      <div className="flex items-baseline justify-between gap-2"><span className="t-label">Connections</span><span className="t-meta">{on} of {rows.length} on</span></div>
      <ul className="m-0 flex list-none flex-col p-0">
        {rows.map((r) => (
          <li key={r.id} className="flex flex-col gap-2 py-2">
            <div className="flex items-center gap-2">
              <div className="flex min-w-0 flex-1 flex-col">
                <span className="flex items-center"><span className="t-body truncate font-semibold">{r.name}</span><Help label={r.name}>{r.what}</Help></span>
                <span className={`t-meta truncate ${r.status.on ? "text-match-text" : ""}`} role="status">{r.status.text}</span>
              </div>
              <button type="button" className="btn ghost t-tab flex-none" aria-label={open === r.id ? `Close ${r.name}` : r.button} aria-expanded={open === r.id} onClick={() => setOpen(open === r.id ? null : r.id)}>{open === r.id ? "Close" : r.status.on ? "Edit" : "Set up"}</button>
            </div>
            {open === r.id && r.id === "gmail" && <GmailAccounts />}
            {open === r.id && r.id === "linkedin" && <LinkedInAlerts />}
            {open === r.id && r.id === "calendar" && calendar}
            {open === r.id && r.id === "docs" && <DocTemplate current={doc ?? ""} onSaved={setDoc} />}
          </li>
        ))}
      </ul>
    </section>
  );
}

function DocTemplate({ current, onSaved }: { current: string; onSaved(id: string): void }) {
  const { api } = useJobs();
  const [v, setV] = useState(current);
  const [msg, setMsg] = useState<{ ok: boolean; text: string } | null>(null);
  const save = async () => {
    try {
      const kit = await api.coverKit();
      const m = v.match(/\/d\/([\w-]+)/);
      const id = (m ? m[1] : v).trim();
      await api.setCoverKit({ ...kit, doc_template: id });
      onSaved(id); setMsg({ ok: true, text: id ? "Saved." : "Template removed." });
    } catch (e) { setMsg({ ok: false, text: e instanceof Error ? e.message : "Not saved." }); }
  };
  return (
    <form className="flex flex-col gap-2" onSubmit={(e) => { e.preventDefault(); void save(); }}>
      <label htmlFor="doc-template" className="t-meta">Paste the link to your Google Doc (or its id)</label>
      <div className="flex gap-2">
        <input id="doc-template" className="field t-data min-w-0 flex-1" value={v} onChange={(e) => setV(e.target.value)} placeholder="https://docs.google.com/document/d/…" />
        <button type="submit" className="btn t-tab">Save</button>
      </div>
      <p className={`t-meta m-0 ${msg && !msg.ok ? "text-fault" : ""}`} role="status">{msg?.text}</p>
    </form>
  );
}

function ago(iso: string): string {
  const m = Math.round((Date.now() - Date.parse(iso)) / 60000);
  return m < 1 ? "just now" : m < 60 ? `${m} min ago` : m < 1440 ? `${Math.round(m / 60)} h ago` : `${Math.round(m / 1440)} d ago`;
}
