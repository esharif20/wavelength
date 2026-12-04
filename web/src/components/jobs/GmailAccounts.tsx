import { useCallback, useEffect, useRef, useState } from "react";
import type { EmailAccount } from "../../lib/jobtypes";
import { useJobs } from "./JobRadar";
import { Help } from "../bits/Help";

/** The written owner steps, used until the build names the shared script. */
export const SETUP_DOC_URL = "https://github.com/esharif20/wavelength/blob/main/tools/gmail-linkedin/SETUP.md";

/** The owner's shared Apps Script link (VITE_GMAIL_SCRIPT_URL, see SETUP.md); only an https script.google.com link is used. */
export function scriptSetupUrl(v: string | undefined): string {
  try {
    const u = new URL((v ?? "").trim());
    if (u.protocol === "https:" && u.hostname === "script.google.com") return u.href;
  } catch { /* unset or not a URL */ }
  return SETUP_DOC_URL;
}

export const SCRIPT_SETUP_URL = scriptSetupUrl(import.meta.env.VITE_GMAIL_SCRIPT_URL as string | undefined);

const ago = (iso: string) => {
  const m = Math.max(0, Math.round((Date.now() - Date.parse(iso)) / 60000));
  return m < 60 ? `${m} min ago` : m < 2880 ? `${Math.round(m / 60)} h ago` : `${Math.round(m / 1440)} days ago`;
};
const hhmm = (t: number | string) => new Date(t).toLocaleTimeString("en-GB", { hour: "2-digit", minute: "2-digit" });

/** The script's time trigger: a new copy has looked at the mailbox once by this long after it connects. */
const CHECK_MS = 15 * 60000;
/** Polling while a script may be about to ask: often enough that the code box appears by itself, for as long as a pair code waits. */
const POLL_MS = 5000;
const POLL_FOR_MS = 15 * 60000;

const STEPS = ["Copy", "Run", "Code", "Connected"] as const;

/** A connected account is taking a new copy (Move to new copy) until repair_until. */
const moving = (a: EmailAccount) => !!a.paired_at && !!a.repair_until && Date.parse(a.repair_until) > Date.now();
/** Connected and sending: a paired keyless account, or a token account (its script holds the token). */
export const connected = (a: EmailAccount) => (a.address ? !!a.paired_at : true);

/**
 * JR-70 "Gmail accounts": up to three, each its own copy of the script. A keyless row walks Copy, Run, Code, Connected;
 * only the current step shows its action, and the list polls while a script may be about to ask, so the code box
 * appears by itself. A new account counts only; "Start reading" makes the api read it, with no change to the script.
 */
export function GmailAccounts({ onList }: { onList?(accounts: EmailAccount[]): void } = {}) {
  const { api } = useJobs();
  const [list, setList] = useState<{ accounts: EmailAccount[]; max: number } | null>(null);
  const [token, setToken] = useState<{ id: string; label: string; token: string } | null>(null);
  const [adding, setAdding] = useState(false);
  const [label, setLabel] = useState("");
  const [address, setAddress] = useState("");
  const [msg, setMsg] = useState<{ ok: boolean; text: string } | null>(null);
  const [busy, setBusy] = useState(false);
  const [pairing, setPairing] = useState<string | null>(null);
  // Rows whose script the owner has opened: the api cannot see a copy being made, so this moves Copy to Run.
  const [opened, setOpened] = useState<ReadonlySet<string>>(new Set());
  const [confirm, setConfirm] = useState<string | null>(null);
  const [stale, setStale] = useState(false);
  // A ref, so a parent's inline callback does not restart the load (and the polling) on every render.
  const tell = useRef(onList);
  tell.current = onList;
  const reload = useCallback(() => api.emailAccounts().then((l) => { setList(l); tell.current?.(l.accounts); }, (e) => setMsg({ ok: false, text: e instanceof Error ? e.message : "Couldn't load your accounts." })), [api]);
  useEffect(() => { void reload(); }, [reload]);
  // Poll while any keyless row has no script yet, or one is moving to a new copy. A row added but not yet paired
  // polls too: its script's first ask is what makes the code box appear.
  const waiting = !!list?.accounts.some((a) => a.address && (!a.paired_at || moving(a)));
  useEffect(() => {
    if (!waiting) return;
    setStale(false);
    const start = Date.now();
    const t = window.setInterval(() => {
      if (Date.now() - start > POLL_FOR_MS) { window.clearInterval(t); setStale(true); return; }
      void reload();
    }, POLL_MS);
    return () => window.clearInterval(t);
  }, [waiting, reload]);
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
    setMsg({ ok: true, text: `Added ${r.account.address ?? r.account.label}. Next: its row above.` });
  });
  const copy = async (t: string) => { try { await navigator.clipboard?.writeText(t); setMsg({ ok: true, text: "Token copied." }); } catch { setMsg({ ok: false, text: "Couldn't copy. Select the token and copy it." }); } };
  const live = (a: EmailAccount, on: boolean) => run(async () => {
    await api.editEmailAccount(a.id, { live: on });
    setConfirm(null);
    setMsg({ ok: true, text: on ? `Reading ${a.address ?? a.label} from its next check.` : `${a.address ?? a.label} is back to counting only.` });
  });
  const accounts = list?.accounts ?? [];
  const full = !!list && accounts.length >= list.max;
  return (
    <div className="flex flex-col gap-3 border-t pt-3" style={{ borderColor: "var(--line-soft)" }} role="group" aria-labelledby="gm-title">
      <span className="flex items-center"><span id="gm-title" className="t-eyebrow">Gmail accounts</span>
        <Help label="Gmail accounts">Each account runs its own copy of a small script in your Gmail. It looks for recruiting mail (applications, assessments, interviews, offers) every 15 minutes and sends only what it finds. It also forwards LinkedIn job alerts. Up to {list?.max ?? 3} accounts.</Help></span>
      {list && accounts.length === 0 && <p className="t-meta m-0">No accounts yet.</p>}
      <ul className="m-0 flex list-none flex-col gap-4 p-0" aria-label="Your Gmail accounts">
        {accounts.map((a) => {
          const move = moving(a);
          const step = !a.address ? 3 : a.pairing ? 2 : a.paired_at && !move ? 3 : opened.has(a.id) ? 1 : 0;
          const open = () => setOpened((s) => new Set(s).add(a.id));
          return (
            <li key={a.id} className="flex flex-col gap-2">
              <div className="flex flex-wrap items-baseline justify-between gap-x-2">
                <span className="t-body font-semibold">{a.label}{a.address && a.address !== a.label && <span className="t-meta font-normal"> · {a.address}</span>}</span>
                {a.address && <Steps step={step} />}
              </div>
              {move && <p className="t-meta m-0" role="status">Moving to a new copy until {hhmm(a.repair_until!)}. The connected copy keeps working until the new one's code is entered.</p>}
              {step === 0 && (
                <div className="flex flex-col gap-1">
                  <p className="t-meta m-0">Open the script signed in as {a.address}, then <strong>ⓘ Overview</strong> → <strong>Make a copy</strong> (the two-pages icon, top right).</p>
                  <a className="btn t-tab self-start" href={SCRIPT_SETUP_URL} target="_blank" rel="noreferrer" onClick={open} aria-label={`Open script for ${a.label}`}>Open script</a>
                </div>
              )}
              {step === 1 && (
                <div className="flex flex-col gap-1">
                  <p className="t-meta m-0">In your copy, choose <code>setup</code> and press Run. A box for its code appears here.
                    <Help label="Run setup">Google says it "hasn't verified this app": the app is your own copy. Press <strong>Advanced</strong>, then <strong>Go to "Copy of Wavelength Gmail" (unsafe)</strong>, then <strong>Allow</strong>. Sign in as {a.address} in that tab: the script runs as whoever is signed in there.</Help></p>
                  <a className="linkbtn t-meta self-start" href={SCRIPT_SETUP_URL} target="_blank" rel="noreferrer">Open script again</a>
                </div>
              )}
              {step === 2 && a.pairing && <PairBox account={a} busy={busy} error={msg && !msg.ok && pairing === a.id ? msg.text : null} onPair={(code) => void run(async () => { await api.pairEmailAccount(a.id, code); setMsg({ ok: true, text: `${a.address} is connected.` }); }, a.id)} />}
              {step === 3 && !move && <Status account={a} />}
              {confirm === a.id && (
                <div className="flex flex-col gap-2 border p-3" style={{ borderColor: "var(--line-mid)" }} role="group" aria-label={`Start reading ${a.label}`}>
                  <p className="t-meta m-0">From its next check, Wavelength reads recruiting mail from {a.address ?? a.label}. It keeps the kind of mail, the company and role, any deadline or link, the sender's domain and one quoted sentence. Never the subject or the text. Nothing changes an application until you confirm it. Mail already counted is not read again.</p>
                  <div className="flex flex-wrap gap-2">
                    <button type="button" className="btn t-tab" disabled={busy} onClick={() => void live(a, true)}>Start reading</button>
                    <button type="button" className="btn ghost t-tab" onClick={() => setConfirm(null)}>Cancel</button>
                  </div>
                </div>
              )}
              <div className="flex flex-wrap items-center gap-2">
                {step === 3 && !move && !a.live && confirm !== a.id && <button type="button" className="btn t-tab" disabled={busy} aria-label={`Start reading ${a.label}`} onClick={() => setConfirm(a.id)}>Start reading</button>}
                {step === 3 && a.live && <button type="button" className="btn ghost t-tab" disabled={busy} aria-label={`Stop reading ${a.label}`} onClick={() => void live(a, false)}>Stop reading</button>}
                {!a.live && a.dry_run && <button type="button" className="btn ghost t-tab" disabled={busy} aria-label={`Recount ${a.label}`} title="Clear the counts and start counting again" onClick={() => void run(() => api.resetDryRun(a.id))}>Recount</button>}
                {!a.address && <button type="button" className="btn ghost t-tab" disabled={busy} onClick={() => void run(async () => { const r = await api.rotateEmailAccountToken(a.id); setToken({ id: a.id, label: a.label, token: r.token }); })}>New token</button>}
                {a.address && a.paired_at && !move && <button type="button" className="btn ghost t-tab" disabled={busy} aria-label={`Move ${a.label} to a new copy`} title="Connect a new copy of the script; this one keeps working until you do" onClick={() => void run(async () => { await api.repairEmailAccount(a.id); })}>Move to new copy</button>}
                <button type="button" className="btn ghost t-tab" disabled={busy} aria-label={`Remove ${a.label}`} onClick={() => void run(async () => { await api.deleteEmailAccount(a.id); setToken((t) => (t?.id === a.id ? null : t)); })}>Remove</button>
              </div>
            </li>
          );
        })}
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
        <button type="button" className="btn ghost t-tab self-start" disabled={full || busy} onClick={() => setAdding(true)}>{full ? "Three accounts is the most" : accounts.length ? "Add another Gmail" : "Add a Gmail account"}</button>
      ) : (
        <form noValidate className="flex flex-wrap gap-2" aria-label="Add a Gmail account" onSubmit={(e) => { e.preventDefault(); void add(); }}>
          <label htmlFor="gm-address" className="sr-only">Gmail address</label>
          <input id="gm-address" type="email" autoComplete="off" className="field min-w-0 flex-1" style={{ minWidth: 200 }} value={address} placeholder="name@gmail.com" onChange={(e) => setAddress(e.target.value)} />
          <label htmlFor="gm-label" className="sr-only">Account label (optional)</label>
          <input id="gm-label" className="field min-w-0" style={{ width: 140 }} value={label} maxLength={40} placeholder="Label (optional)" onChange={(e) => setLabel(e.target.value)} />
          <button type="submit" className="btn t-tab" disabled={busy}>Add account</button>
          <button type="button" className="btn ghost t-tab" onClick={() => setAdding(false)}>Cancel</button>
        </form>
      )}
      {stale && <button type="button" className="linkbtn t-meta self-start" onClick={() => { setStale(false); void reload(); }}>Refresh</button>}
      <p className={`t-meta m-0 ${msg && !msg.ok ? "text-fault" : ""}`} role="status">{msg && !(pairing && !msg.ok) ? msg.text : null}</p>
    </div>
  );
}

/** Copy → Run → Code → Connected; the current step is marked for screen readers too. */
function Steps({ step }: { step: number }) {
  return (
    <ol className="m-0 flex list-none gap-2 p-0" aria-label="Setup steps">
      {STEPS.map((s, i) => (
        <li key={s} className={`t-meta ${i === step ? "font-semibold" : ""} ${i < step || step === 3 ? "text-match-text" : ""}`} style={i > step ? { opacity: 0.55 } : undefined} aria-current={i === step ? "step" : undefined}>
          {i < step ? "✓ " : ""}{s}
        </li>
      ))}
    </ol>
  );
}

/** What a connected account is doing: a new one says when its first check is due, then its counts or last mail. */
function Status({ account: a }: { account: EmailAccount }) {
  const first = a.paired_at ? Date.parse(a.paired_at) + CHECK_MS : 0;
  const counts = a.dry_run && a.dry_run.received > 0 ? a.dry_run : null;
  const mode = a.live ? "Reading mail" : "Counting only";
  const head = a.last_received_at || counts ? mode : first > Date.now() ? `Connected · first check by ${hhmm(first)}` : "Connected · no job mail yet";
  return (
    <div className="flex flex-col gap-0.5" role="status">
      <span className="t-meta flex flex-wrap items-center"><span className="text-match-text">{head}</span>
        {a.last_received_at && <span>&nbsp;· last mail {ago(a.last_received_at)}</span>}
        {a.live
          ? <Help label="Reading mail">Wavelength reads the recruiting mail this account's script sends and suggests changes to your applications. It keeps the kind of mail, company, role, any deadline or link, the sender's domain and one quoted sentence; never the subject or the text.</Help>
          : <Help label="Counting only">The script sends what it finds and Wavelength only counts it: nothing is kept. When the counts look right, press Start reading.</Help>}
      </span>
      {counts && !a.live && (
        <span className="t-meta" data-testid={`dry-${a.id}`}>{counts.received} found{Object.keys(counts.by_label).length ? `: ${Object.entries(counts.by_label).map(([k, n]) => `${n} ${k}`).join(", ")}` : ""}
          <Help label="The counts">{counts.by_rules} read by the rules, {counts.needs_model} would need the model. Nothing is kept from counting.</Help></span>
      )}
    </div>
  );
}

/** A script for this address is waiting: the owner types the six digits it logged. The api says how many tries are left. */
function PairBox({ account, busy, error, onPair }: { account: EmailAccount; busy: boolean; error: string | null; onPair(code: string): void }) {
  const [code, setCode] = useState("");
  const ok = /^\d{6}$/.test(code);
  return (
    <form className="flex flex-col gap-1" onSubmit={(e) => { e.preventDefault(); if (ok) onPair(code); }}>
      <label htmlFor={`pair-${account.id}`} className="t-meta">A script for {account.address} wants to connect. Type the code from its log:</label>
      {account.pairing?.fingerprint && <p id={`pair-fp-${account.id}`} className="t-meta m-0">Only approve if you just pressed Run: your script's log shows fingerprint <strong className="t-data">{account.pairing.fingerprint}</strong>. Never enter a code a website or message gave you.</p>}
      <div className="flex flex-wrap items-center gap-2">
        <input id={`pair-${account.id}`} aria-describedby={account.pairing?.fingerprint ? `pair-fp-${account.id}` : undefined} className="field t-data" style={{ width: 120 }} inputMode="numeric" autoComplete="one-time-code" maxLength={6} placeholder="6 digits" value={code} onChange={(e) => setCode(e.target.value.replace(/\D/g, ""))} />
        <button type="submit" className="btn t-tab" disabled={!ok || busy}>Connect</button>
        <span className="t-meta">{account.paired_at ? "It replaces the connected copy. " : ""}Waits until {hhmm(account.pairing!.expires_at)}.</span>
      </div>
      {error && <p role="alert" className="t-meta m-0 text-fault">{error}</p>}
    </form>
  );
}
