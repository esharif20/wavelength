import { useCallback, useEffect, useState } from "react";
import type { EmailAccount } from "../../lib/jobtypes";
import { useJobs } from "./JobRadar";

/** Where the shared Apps Script copy lives until lane mail sends its "Make a copy" link. */
export const SCRIPT_SETUP_URL = "https://github.com/esharif20/wavelength/tree/main/tools/gmail-linkedin";

const ago = (iso: string | null) => {
  if (!iso) return "nothing yet";
  const m = Math.max(0, Math.round((Date.now() - Date.parse(iso)) / 60000));
  return m < 60 ? `${m} min ago` : m < 2880 ? `${Math.round(m / 60)} h ago` : `${Math.round(m / 1440)} days ago`;
};

/**
 * JR-70 "Gmail accounts": up to three, each its own script and token. The token shows once, right after it is made or rotated
 * (the api keeps only a hash). One account can write the calendar. Each shows when it last sent mail and what its dry run counted.
 */
export function GmailAccounts() {
  const { api } = useJobs();
  const [list, setList] = useState<{ accounts: EmailAccount[]; max: number } | null>(null);
  const [token, setToken] = useState<{ id: string; label: string; token: string } | null>(null);
  const [adding, setAdding] = useState(false);
  const [label, setLabel] = useState("");
  const [msg, setMsg] = useState<{ ok: boolean; text: string } | null>(null);
  const [busy, setBusy] = useState(false);
  const reload = useCallback(() => api.emailAccounts().then(setList, (e) => setMsg({ ok: false, text: e instanceof Error ? e.message : "Couldn't load your accounts." })), [api]);
  useEffect(() => { void reload(); }, [reload]);
  const run = async (f: () => Promise<void>) => {
    setBusy(true); setMsg(null);
    try { await f(); await reload(); } catch (e) { setMsg({ ok: false, text: e instanceof Error ? e.message : "That didn't work." }); } finally { setBusy(false); }
  };
  const add = () => run(async () => {
    const l = label.trim();
    if (!l) throw new Error("Give the account a label, like “Personal” or “University”.");
    const r = await api.addEmailAccount(l);
    setToken({ id: r.account.id, label: r.account.label, token: r.token }); setLabel(""); setAdding(false);
  });
  const copy = async (t: string) => { try { await navigator.clipboard?.writeText(t); setMsg({ ok: true, text: "Token copied." }); } catch { setMsg({ ok: false, text: "Couldn't copy. Select the token and copy it." }); } };
  const full = !!list && list.accounts.length >= list.max;
  return (
    <div className="flex flex-col gap-3 border-t pt-3" style={{ borderColor: "var(--line-soft)" }} role="group" aria-labelledby="gm-title">
      <span id="gm-title" className="t-label">Gmail accounts</span>
      <p className="t-meta m-0">Each account runs its own small script that reads recruiting mail (applications, assessments, interviews, offers) and sends only what it finds. Up to {list?.max ?? 3}.</p>
      <p className="t-meta m-0">One account writes your assessments and interviews to its calendar. Switching the writer does not copy old events, and sharing that calendar with another account is done by hand (see the script's README).</p>
      {list && list.accounts.length === 0 && <p className="t-meta m-0">No accounts yet.</p>}
      <ul className="m-0 flex list-none flex-col gap-3 p-0" aria-label="Your Gmail accounts">
        {(list?.accounts ?? []).map((a) => (
          <li key={a.id} className="flex flex-col gap-1">
            <div className="flex flex-wrap items-baseline justify-between gap-2">
              <span className="t-body font-semibold">{a.label}</span>
              <span className="t-meta" role="status">last mail: {ago(a.last_received_at)}{a.calendar ? (a.last_written_at ? `; calendar last written ${ago(a.last_written_at)}` : "; no calendar events written yet") : ""}</span>
            </div>
            {a.dry_run && a.dry_run.received > 0 ? (
              <p className="t-meta m-0" data-testid={`dry-${a.id}`}>Dry run: {a.dry_run.received} found, {a.dry_run.by_rules} read by rules, {a.dry_run.needs_model} need the model{Object.keys(a.dry_run.by_label).length ? ` (${Object.entries(a.dry_run.by_label).map(([k, n]) => `${n} ${k}`).join(", ")})` : ""}. Nothing is kept from a dry run.</p>
            ) : <p className="t-meta m-0">No dry run counted yet.</p>}
            <div className="flex flex-wrap items-center gap-2">
              <label className="t-meta flex items-center gap-2"><input type="checkbox" checked={a.calendar} disabled={busy} onChange={(e) => void run(async () => { await api.editEmailAccount(a.id, { calendar: e.target.checked }); })} />Writes the calendar</label>
              <button type="button" className="btn ghost t-tab" disabled={busy} onClick={() => void run(async () => { const r = await api.rotateEmailAccountToken(a.id); setToken({ id: a.id, label: a.label, token: r.token }); })}>New token</button>
              {a.dry_run && <button type="button" className="btn ghost t-tab" disabled={busy} onClick={() => void run(() => api.resetDryRun(a.id))}>Reset count</button>}
              <button type="button" className="btn ghost t-tab" disabled={busy} aria-label={`Remove ${a.label}`} onClick={() => void run(async () => { await api.deleteEmailAccount(a.id); setToken((t) => (t?.id === a.id ? null : t)); })}>Remove</button>
            </div>
          </li>
        ))}
      </ul>
      {token && (
        <div className="flex flex-col gap-1 border p-3" style={{ borderColor: "var(--match)" }} role="status">
          <span className="t-label">Token for {token.label}: shown only now</span>
          <div className="flex gap-2">
            <input readOnly aria-label="Gmail account token" className="field t-data min-w-0 flex-1" value={token.token} onFocus={(e) => e.currentTarget.select()} />
            <button type="button" className="btn t-tab" onClick={() => void copy(token.token)}>Copy</button>
          </div>
          <button type="button" className="linkbtn t-meta self-start" onClick={() => setToken(null)}>I've pasted it</button>
        </div>
      )}
      {!adding ? (
        <button type="button" className="btn ghost t-tab self-start" disabled={full || busy} onClick={() => setAdding(true)}>{full ? "Three accounts is the most" : "Add a Gmail account"}</button>
      ) : (
        <div className="flex flex-col gap-2">
          <ol className="m-0 flex list-decimal flex-col gap-1 pl-5" aria-label="Add a Gmail account">
            <li className="t-meta">Name it, then copy the token it shows. <form className="mt-1 flex gap-2" onSubmit={(e) => { e.preventDefault(); void add(); }}>
              <label htmlFor="gm-label" className="sr-only">Account label</label>
              <input id="gm-label" className="field min-w-0 flex-1" value={label} maxLength={40} placeholder="e.g. Personal" onChange={(e) => setLabel(e.target.value)} />
              <button type="submit" className="btn t-tab" disabled={busy}>Make token</button>
              <button type="button" className="btn ghost t-tab" onClick={() => setAdding(false)}>Cancel</button></form></li>
            <li className="t-meta"><a href={SCRIPT_SETUP_URL} target="_blank" rel="noreferrer">Open setup</a> while signed in to that Gmail account, make a copy, and paste the token between the quotes on the <code>SETUP_TOKEN</code> line.</li>
            <li className="t-meta">Choose <code>setup</code> and press Run, then allow the access Google asks for. It starts in dry-run mode: it counts what it finds and keeps nothing. Then delete the token from the script and save.</li>
          </ol>
        </div>
      )}
      <p className={`t-meta m-0 ${msg && !msg.ok ? "text-fault" : ""}`} role="status">{msg?.text}</p>
    </div>
  );
}
