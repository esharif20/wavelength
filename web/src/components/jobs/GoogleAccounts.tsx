import { useEffect, useState } from "react";
import { useJobs } from "./JobRadar";
import { config } from "../../lib/config";
import { Cancelled, pickDoc, requestCode } from "../../lib/gis";
import type { GoogleConnection, GoogleConnections } from "../../lib/jobtypes";
import { Help } from "../bits/Help";

/**
 * Connections B: one row per Google account. Each can write the Wavelength calendar (one account at a time) and
 * hold the Docs template the owner picked. Gmail reading is not here: it stays with the paired script. The api keeps
 * each account's refresh token sealed and revokes it on Disconnect.
 */
export function GoogleAccounts({ onTemplate, onState }: { onTemplate(id: string): void; onState?(s: { configured: boolean; count: number }): void }) {
  const { api } = useJobs();
  const [data, setData] = useState<GoogleConnections | null>(null);
  const [off, setOff] = useState(false);
  const [busy, setBusy] = useState<string | null>(null);
  const [msg, setMsg] = useState<{ ok: boolean; text: string } | null>(null);
  const [confirm, setConfirm] = useState<string | null>(null);
  useEffect(() => {
    let stop = false;
    api.googleConnections().then((d) => { if (!stop) setData(d); }, () => { if (!stop) setOff(true); });
    return () => { stop = true; };
  }, [api]);
  useEffect(() => { onState?.({ configured: !off, count: data?.connections.length ?? 0 }); }, [off, data]); // eslint-disable-line react-hooks/exhaustive-deps

  if (off) return null;
  const list = data?.connections ?? [];
  const put = (c: GoogleConnection) => setData((d) => d && { ...d, connections: d.connections.some((x) => x.id === c.id)
    ? d.connections.map((x) => (x.id === c.id ? c : c.calendar_writer ? { ...x, calendar_writer: false } : x)) : [...d.connections, c] });
  const run = async (key: string, f: () => Promise<string | void>) => {
    setBusy(key); setMsg(null);
    try { const t = await f(); if (t) setMsg({ ok: true, text: t }); }
    catch (e) { if (!(e instanceof Cancelled)) setMsg({ ok: false, text: e instanceof Error ? e.message : "That did not work." }); }
    finally { setBusy(null); }
  };
  const connect = () => run("connect", async () => {
    const code = await requestCode(data!.client_id);
    const c = await api.connectGoogle(code);
    put(c);
    return `${c.email} connected.`;
  });
  const useCal = (c: GoogleConnection) => run(`cal-${c.id}`, async () => { put(await api.useGoogleCalendar(c.id)); return "Interviews and deadlines now go to the Wavelength calendar in " + c.email + "."; });
  const pick = (c: GoogleConnection) => run(`doc-${c.id}`, async () => {
    const doc = await pickDoc({ clientId: data!.client_id, appId: data!.picker_app_id, apiKey: config.firebaseApiKey, email: c.email });
    if (!doc) return;
    put(await api.setGoogleTemplate(c.id, doc.id));
    // The cover kit's template is what filling a letter opens; keep the two the same.
    const kit = await api.coverKit();
    await api.setCoverKit({ ...kit, doc_template: doc.id });
    onTemplate(doc.id);
    return "Template saved.";
  });
  const disconnect = (c: GoogleConnection) => run(`del-${c.id}`, async () => {
    await api.disconnectGoogle(c.id);
    setConfirm(null);
    setData((d) => d && { ...d, connections: d.connections.filter((x) => x.id !== c.id) });
    return `${c.email} disconnected. Wavelength's access was removed at Google.`;
  });

  return (
    <div className="flex flex-col gap-2 py-2">
      <div className="flex items-center gap-2">
        <div className="flex min-w-0 flex-1 flex-col">
          <span className="flex items-center"><span className="t-body truncate font-semibold">Google accounts</span>
            <Help label="Google accounts">Calendar: Wavelength makes its own "Wavelength" calendar and writes interviews and assessment deadlines there; it cannot see your other calendars. Docs: Wavelength can open only the one document you pick. Gmail is read by the Gmail script, not here.</Help></span>
          <span className={`t-meta truncate ${list.length ? "text-match-text" : ""}`} role="status">{data === null ? "checking…" : list.length ? `${list.length} connected` : "none yet"}</span>
        </div>
        <button type="button" className="btn ghost t-tab flex-none" disabled={data === null || busy === "connect"} onClick={() => void connect()} aria-label="Connect a Google account">{busy === "connect" ? "Connecting…" : "Connect"}</button>
      </div>
      {list.length > 0 && (
        <ul className="m-0 flex list-none flex-col gap-2 p-0">
          {list.map((c) => (
            <li key={c.id} role="group" aria-label={`Google account ${c.email}`} className="gacct flex flex-col gap-1">
              <div className="flex items-center gap-2">
                <span className="t-body min-w-0 flex-1 truncate">{c.email}</span>
                <button type="button" className="linkbtn t-meta flex-none" aria-label={`Disconnect ${c.email}`} onClick={() => setConfirm(c.id)}>Disconnect</button>
              </div>
              <div className="flex items-center gap-2">
                <span className="t-label w-[72px] flex-none">Calendar</span>
                {!c.calendar ? <span className="t-meta">not granted: connect again and tick calendar</span>
                  : c.calendar_writer ? <span className="t-meta text-match-text">Writing to your Wavelength calendar</span>
                  : <button type="button" className="btn ghost t-tab" disabled={busy === `cal-${c.id}`} onClick={() => void useCal(c)}>Use for calendar</button>}
              </div>
              <div className="flex items-center gap-2">
                <span className="t-label w-[72px] flex-none">Docs</span>
                {!c.docs ? <span className="t-meta">not granted: connect again and tick Docs</span> : (
                  <>
                    {c.template && <span className="t-meta min-w-0 flex-1 truncate" title={c.template.name}>Template: {c.template.name}</span>}
                    <button type="button" className={c.template ? "linkbtn t-meta flex-none" : "btn ghost t-tab"} disabled={busy === `doc-${c.id}`}
                      aria-label={c.template ? "Change Docs template" : "Pick Docs template"} onClick={() => void pick(c)}>{c.template ? "Change" : "Pick Docs template"}</button>
                  </>
                )}
              </div>
              {confirm === c.id && (
                <div className="flex flex-wrap items-center gap-2" role="alertdialog" aria-label={`Disconnect ${c.email}?`}>
                  <span className="t-meta">Remove Wavelength's access to this account at Google? The Wavelength calendar stays in your Google Calendar.</span>
                  <button type="button" className="btn t-tab" disabled={busy === `del-${c.id}`} onClick={() => void disconnect(c)}>Yes, disconnect</button>
                  <button type="button" className="btn ghost t-tab" onClick={() => setConfirm(null)}>Cancel</button>
                </div>
              )}
            </li>
          ))}
        </ul>
      )}
      {msg && <p className={`t-meta m-0 ${msg.ok ? "" : "text-fault"}`} role="status">{msg.text}</p>}
    </div>
  );
}
