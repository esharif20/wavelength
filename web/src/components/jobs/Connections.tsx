import { useEffect, useState } from "react";
import { GmailAccounts, connected } from "./GmailAccounts";
import type { EmailAccount } from "../../lib/jobtypes";
import { GoogleAccounts } from "./GoogleAccounts";
import { LinkedInAlerts } from "../linkedin/LinkedInAlerts";
import { useJobs } from "./JobRadar";
import { Help } from "../bits/Help";

type Status = { text: string; on: boolean | null };

/**
 * JR-62: everything that feeds or reads from Wavelength in one place, each with a live status and one button to set up.
 * No new auth: every row uses a token or link the app already makes. Statuses come from what the api already returns:
 * LinkedIn alerts from the inbox's "from LinkedIn" list, the Docs template from the cover kit, the calendar feed from
 * Connections B: calendar and the Docs template are per Google account (GoogleAccounts); the .ics feed moved under
 * More on the Profile page. The paste-a-link Docs row shows only while the api has no OAuth client configured.
 */
export function Connections() {
  const { api } = useJobs();
  const [open, setOpen] = useState<"gmail" | "linkedin" | "docs" | null>(null);
  const [google, setGoogle] = useState<{ configured: boolean; count: number }>({ configured: true, count: 0 });
  const [received, setReceived] = useState<number | null>(null);
  const [doc, setDoc] = useState<string | null>(null);
  const [accts, setAccts] = useState<EmailAccount[] | null>(null);
  useEffect(() => {
    let off = false;
    api.inbox().then((i) => { if (!off) setReceived(((i as { from_linkedin?: { items?: unknown[] } }).from_linkedin?.items ?? []).length); }, () => { if (!off) setReceived(0); });
    api.emailAccounts().then((a) => { if (!off) setAccts(a.accounts); }, () => { if (!off) setAccts([]); });
    api.coverKit().then((k) => { if (!off) setDoc(k.doc_template ?? ""); }, () => { if (!off) setDoc(""); });
    return () => { off = true; };
  }, [api]);
  const live = (accts ?? []).filter(connected);
  const setting = (accts?.length ?? 0) - live.length;
  // The paired Gmail script forwards LinkedIn alerts too, so with one connected there is nothing more to set up.
  const via = live[0];
  const jobs = received === null ? "checking…" : `${received} ${received === 1 ? "job" : "jobs"} received`;
  const rows: { id: "gmail" | "linkedin" | "docs"; name: string; what: string; status: Status; button?: string }[] = [
    { id: "gmail", name: "Gmail accounts", what: "Recruiting mail (applications, assessments, interviews) from up to three Gmail accounts.",
      status: accts === null ? { text: "checking…", on: null } : accts.length ? { text: [live.length ? `${live.length} connected` : "", setting ? `${setting} setting up` : ""].filter(Boolean).join(", "), on: live.length > 0 } : { text: "none yet", on: false }, button: "Set up Gmail accounts" },
    via
      ? { id: "linkedin", name: "LinkedIn alerts", what: "Your connected Gmail script forwards LinkedIn job alerts here too: nothing more to set up.",
        status: { text: `via ${via.label} · ${jobs}`, on: true } }
      : { id: "linkedin", name: "LinkedIn alerts", what: "A small Gmail script forwards your LinkedIn job alerts here.",
        status: received === null ? { text: "checking…", on: null } : received > 0 ? { text: `active: ${jobs}`, on: true } : { text: "nothing received yet", on: false }, button: "Set up the Gmail script" },
    ...(google.configured ? [] : [{ id: "docs" as const, name: "Docs template", what: "A Google Doc your cover letters are filled into.",
      status: doc === null ? { text: "checking…", on: null } : doc ? { text: "active", on: true } : { text: "not set", on: false }, button: "Set the template" }]),
  ];
  const on = rows.filter((r) => r.status.on).length + (google.configured && google.count > 0 ? 1 : 0);
  const total = rows.length + (google.configured ? 1 : 0);
  // One line per connection: name, "?" for what it is, status, and the set-up button (its full name stays the
  // accessible name; the visible word is short so the row fits the CV column).
  return (
    <section aria-label="Connections" className="flex flex-col gap-1 border-t pt-3" style={{ borderColor: "var(--line-soft)" }}>
      <div className="flex items-baseline justify-between gap-2"><span className="t-label">Connections</span><span className="t-meta">{on} of {total} on</span></div>
      <ul className="m-0 flex list-none flex-col p-0">
        {rows.map((r) => (
          <li key={r.id} className="flex flex-col gap-2 py-2">
            <div className="flex items-center gap-2">
              <div className="flex min-w-0 flex-1 flex-col">
                <span className="flex items-center"><span className="t-body truncate font-semibold">{r.name}</span><Help label={r.name}>{r.what}</Help></span>
                <span className={`t-meta truncate ${r.status.on ? "text-match-text" : ""}`} role="status">{r.status.text}</span>
              </div>
              {r.button && <button type="button" className="btn ghost t-tab flex-none" aria-label={open === r.id ? `Close ${r.name}` : r.button} aria-expanded={open === r.id} onClick={() => setOpen(open === r.id ? null : r.id)}>{open === r.id ? "Close" : r.status.on ? "Edit" : "Set up"}</button>}
            </div>
            {open === r.id && r.id === "gmail" && <GmailAccounts onList={setAccts} />}
            {open === r.id && r.id === "linkedin" && r.button && <LinkedInAlerts />}
            {open === r.id && r.id === "docs" && <DocTemplate current={doc ?? ""} onSaved={setDoc} />}
          </li>
        ))}
      </ul>
      <GoogleAccounts onTemplate={setDoc} onState={setGoogle} />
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
