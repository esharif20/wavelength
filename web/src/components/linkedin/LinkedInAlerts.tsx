import { useState } from "react";
import { useJobs } from "../jobs/JobRadar";

const SCRIPT_DIR = "https://github.com/esharif20/wavelength/tree/main/tools/gmail-linkedin";

/**
 * JR-34: forward LinkedIn job alert emails from the owner's Gmail into Job Radar.
 * The token is shown once, right after it is made: the api keeps only its hash.
 * Owner only; ProfileView hides it in the sample and sandbox.
 */
export function LinkedInAlerts() {
  const { api } = useJobs();
  const [token, setToken] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [msg, setMsg] = useState<{ ok: boolean; text: string } | null>(null);
  const run = async (f: () => Promise<void>) => {
    setBusy(true); setMsg(null);
    try { await f(); } catch (e) { setMsg({ ok: false, text: e instanceof Error ? e.message : "That didn't work." }); } finally { setBusy(false); }
  };
  const make = (again: boolean) => run(async () => {
    const r = await api.emailIngestToken();
    setToken(r.token);
    setMsg({ ok: true, text: again ? "New token made. The old one stops working: paste this one into the script." : "Token made. It is shown only now; copy it into the script." });
  });
  const off = () => run(async () => { await api.deleteEmailIngestToken(); setToken(null); setMsg({ ok: true, text: "LinkedIn alerts turned off. The script's token no longer works." }); });
  const copy = async (text: string, what: string) => { await navigator.clipboard?.writeText(text); setMsg({ ok: true, text: `${what} copied.` }); };
  const apiUrl = (api.base ?? location.origin).replace(/\/+$/, "");
  return (
    <div className="flex flex-col gap-2 border-t pt-3" style={{ borderColor: "var(--line-soft)" }}>
      <span className="t-label" id="li-title">LinkedIn alerts</span>
      <p className="t-meta m-0">
        A Google Apps Script in your Gmail forwards LinkedIn job alert emails here every 15 minutes. It reads only mail from LinkedIn's two alert senders.
      </p>
      {!token ? (
        <div className="flex flex-wrap items-center gap-2">
          <button type="button" className="btn ghost t-tab" onClick={() => void make(false)} disabled={busy}>Make token</button>
          <button type="button" className="btn ghost t-tab" onClick={() => void off()} disabled={busy}>Turn off alerts</button>
        </div>
      ) : (
        <>
          <label htmlFor="li-token" className="sr-only">Email-ingest token</label>
          <input id="li-token" readOnly value={token} className="field t-data w-full" onFocus={(e) => e.currentTarget.select()} />
          <div className="flex flex-wrap items-center gap-2">
            <button type="button" className="btn ghost t-tab" onClick={() => void copy(token, "Token")}>Copy token</button>
            <button type="button" className="btn ghost t-tab" onClick={() => void make(true)} disabled={busy}>Rotate</button>
            <button type="button" className="btn ghost t-tab" onClick={() => void off()} disabled={busy}>Turn off alerts</button>
          </div>
          <ol className="t-meta m-0 flex flex-col gap-1 pl-5" aria-label="Set up the Gmail script">
            <li>Open <a href="https://script.new" target="_blank" rel="noreferrer">script.new</a> in the Gmail account that gets the alerts.</li>
            <li>In Project Settings tick "Show appsscript.json", then paste <a href={SCRIPT_DIR} target="_blank" rel="noreferrer">appsscript.json</a> over the editor's copy.</li>
            <li>Paste <a href={SCRIPT_DIR} target="_blank" rel="noreferrer">Code.gs</a> over the editor's Code.gs and save.</li>
            <li>
              In Script Properties, set WAVELENGTH_TOKEN to the token above and WAVELENGTH_API to <code className="t-data">{apiUrl}</code>{" "}
              <button type="button" className="btn ghost t-tab" onClick={() => void copy(apiUrl, "Api URL")}>Copy api URL</button>
            </li>
            <li>Run dryRun once to authorise Gmail and outgoing requests; the log lists what it would send.</li>
            <li>Add a trigger: function run, time-driven, every 15 minutes.</li>
          </ol>
        </>
      )}
      <p className={`t-meta m-0 ${msg && !msg.ok ? "text-fault" : ""}`} role="status">{msg?.text}</p>
    </div>
  );
}
