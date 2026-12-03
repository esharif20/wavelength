import { useCallback, useEffect, useState } from "react";
import type { EmailAccount } from "../../lib/jobtypes";
import { useJobs } from "./JobRadar";

/** Where the shared Apps Script copy lives until lane mail sends its "Make a copy" link. */
/** The written owner steps, used until the build names the shared script. */
export const SETUP_DOC_URL = "https://github.com/esharif20/wavelength/blob/main/tools/gmail-linkedin/SETUP.md";

/** The owner's shared Apps Script "make a copy" link (VITE_GMAIL_SCRIPT_URL, see SETUP.md); only an https script.google.com link is used. */
export function scriptSetupUrl(v: string | undefined): string {
  try {
    const u = new URL((v ?? "").trim());
    if (u.protocol === "https:" && u.hostname === "script.google.com") return u.href;
  } catch { /* unset or not a URL */ }
  return SETUP_DOC_URL;
}

export const SCRIPT_SETUP_URL = scriptSetupUrl(import.meta.env.VITE_GMAIL_SCRIPT_URL as string | undefined);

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
  const [address, setAddress] = useState("");
  const [msg, setMsg] = useState<{ ok: boolean; text: string } | null>(null);
  const [busy, setBusy] = useState(false);
  const [pairing, setPairing] = useState<string | null>(null);
  const reload = useCallback(() => api.emailAccounts().then(setList, (e) => setMsg({ ok: false, text: e instanceof Error ? e.message : "Couldn't load your accounts." })), [api]);
  useEffect(() => { void reload(); }, [reload]);
  const waiting = !!list?.accounts.some((a) => a.pairing);
  useEffect(() => { if (!waiting) return; const t = window.setInterval(() => void reload(), 10000); return () => window.clearInterval(t); }, [waiting, reload]);
  const run = async (f: () => Promise<void>, pairId?: string) => {
    setBusy(true); setMsg(null); setPairing(pairId ?? null);
    try { await f(); await reload(); } catch (e) { setMsg({ ok: false, text: e instanceof Error ? e.message : "That didn't work." }); } finally { setBusy(false); }
  };
  const add = () => run(async () => {
    const a = address.trim();
    if (!/^[^@\s]+@[^@\s]+\.[^@\s]+$/.test(a)) throw new Error("Type the Gmail address exactly as Google shows it, like name@gmail.com.");
    const r = await api.addEmailAccount(label.trim(), a);
    if (r.token) setToken({ id: r.account.id, label: r.account.label, token: r.token });
    setLabel(""); setAddress(""); setAdding(false);
    setMsg({ ok: true, text: `Added ${r.account.address ?? r.account.label}. Now make its copy of the script (steps above).` });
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
              <span className="t-body font-semibold">{a.label}{a.address && a.address !== a.label && <span className="t-meta font-normal"> · {a.address}</span>}</span>
              <span className="t-meta" role="status">last mail: {ago(a.last_received_at)}{a.calendar ? (a.last_written_at ? `; calendar last written ${ago(a.last_written_at)}` : "; no calendar events written yet") : ""}</span>
            </div>
            {a.address && a.pairing && <PairBox account={a} busy={busy} error={msg && !msg.ok && pairing === a.id ? msg.text : null} onPair={(code) => void run(async () => { await api.pairEmailAccount(a.id, code); setMsg({ ok: true, text: `${a.address} is connected.` }); }, a.id)} />}
            {a.address && a.paired_at && !a.pairing && a.repair_until && new Date(a.repair_until) > new Date() && <p className="t-meta m-0" role="status">Waiting for a new script until {new Date(a.repair_until).toLocaleTimeString("en-GB", { hour: "2-digit", minute: "2-digit" })}: open the new copy, Run <code>setup</code>, then enter the code it logs here. The connected copy keeps working until you do.</p>}
            {a.address && !a.pairing && !a.paired_at && <p className="t-meta m-0">Not connected yet: make a copy of the script, open it, press Run on <code>setup</code>, and Allow. A box for the code appears here.</p>}
            {a.dry_run && a.dry_run.received > 0 ? (
              <p className="t-meta m-0" data-testid={`dry-${a.id}`}>Dry run: {a.dry_run.received} found, {a.dry_run.by_rules} read by rules, {a.dry_run.needs_model} need the model{Object.keys(a.dry_run.by_label).length ? ` (${Object.entries(a.dry_run.by_label).map(([k, n]) => `${n} ${k}`).join(", ")})` : ""}. Nothing is kept from a dry run.</p>
            ) : <p className="t-meta m-0">No dry run counted yet.</p>}
            <div className="flex flex-wrap items-center gap-2">
              <label className="t-meta flex items-center gap-2"><input type="checkbox" checked={a.calendar} disabled={busy} onChange={(e) => void run(async () => { await api.editEmailAccount(a.id, { calendar: e.target.checked }); })} />Writes the calendar</label>
              {!a.address && <button type="button" className="btn ghost t-tab" disabled={busy} onClick={() => void run(async () => { const r = await api.rotateEmailAccountToken(a.id); setToken({ id: a.id, label: a.label, token: r.token }); })}>New token</button>}
              {a.address && a.paired_at && !a.pairing && !(a.repair_until && new Date(a.repair_until) > new Date()) && <button type="button" className="btn ghost t-tab" disabled={busy} aria-label={`Re-pair ${a.label}`} title="Move this account to another copy of the script" onClick={() => void run(async () => { await api.repairEmailAccount(a.id); })}>Re-pair</button>}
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
            <li className="t-meta">Type the Gmail address exactly as Google shows it. <form className="mt-1 flex flex-wrap gap-2" onSubmit={(e) => { e.preventDefault(); void add(); }}>
              <label htmlFor="gm-address" className="sr-only">Gmail address</label>
              <input id="gm-address" type="email" autoComplete="off" className="field min-w-0 flex-1" style={{ minWidth: 200 }} value={address} placeholder="name@gmail.com" onChange={(e) => setAddress(e.target.value)} />
              <label htmlFor="gm-label" className="sr-only">Account label (optional)</label>
              <input id="gm-label" className="field min-w-0" style={{ width: 160 }} value={label} maxLength={40} placeholder="Label (optional)" onChange={(e) => setLabel(e.target.value)} />
              <button type="submit" className="btn t-tab" disabled={busy}>Add account</button>
              <button type="button" className="btn ghost t-tab" onClick={() => setAdding(false)}>Cancel</button></form></li>
            <li className="t-meta">Signed in to that Gmail account, make a copy of the script, then <a href={SCRIPT_SETUP_URL} target="_blank" rel="noreferrer">Open setup</a>. Nothing to paste: it signs in as that address.</li>
            <li className="t-meta">Choose <code>setup</code>, press Run, then Allow the access Google asks for. It logs a six-digit code: type it into the box that appears on this account\u2019s row. It starts in dry-run mode: it counts what it finds and keeps nothing.</li>
          </ol>
        </div>
      )}
      {waiting && <button type="button" className="linkbtn t-meta self-start" onClick={() => void reload()}>Refresh</button>}
      <p className={`t-meta m-0 ${msg && !msg.ok ? "text-fault" : ""}`} role="status">{msg && !(pairing && !msg.ok) ? msg.text : null}</p>
    </div>
  );
}

/** A script for this address is waiting: the owner types the six digits it logged. The api says how many tries are left. */
function PairBox({ account, busy, error, onPair }: { account: EmailAccount; busy: boolean; error: string | null; onPair(code: string): void }) {
  const [code, setCode] = useState("");
  const ok = /^\d{6}$/.test(code);
  return (
    <form className="flex flex-col gap-1" onSubmit={(e) => { e.preventDefault(); if (ok) onPair(code); }}>
      <label htmlFor={`pair-${account.id}`} className="t-meta">A script for {account.address} wants to connect. Check the code in its log:</label>
      {account.pairing?.fingerprint && <p id={`pair-fp-${account.id}`} className="t-meta m-0">Only approve if you just pressed Run: your script's log shows fingerprint <strong className="t-data">{account.pairing.fingerprint}</strong>. Never enter a code a website or message gave you.</p>}
      <div className="flex flex-wrap items-center gap-2">
        <input id={`pair-${account.id}`} aria-describedby={account.pairing?.fingerprint ? `pair-fp-${account.id}` : undefined} className="field t-data" style={{ width: 120 }} inputMode="numeric" autoComplete="one-time-code" maxLength={6} placeholder="6 digits" value={code} onChange={(e) => setCode(e.target.value.replace(/\D/g, ""))} />
        <button type="submit" className="btn t-tab" disabled={!ok || busy}>Connect</button>
        <span className="t-meta">{account.paired_at ? "It would replace the connected copy. " : ""}Waits until {new Date(account.pairing!.expires_at).toLocaleTimeString("en-GB", { hour: "2-digit", minute: "2-digit" })}.</span>
      </div>
      {error && <p role="alert" className="t-meta m-0 text-fault">{error}</p>}
    </form>
  );
}
