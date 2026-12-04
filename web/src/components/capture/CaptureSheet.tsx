import { useId, useState } from "react";
import { useSession } from "../../lib/session";
import { navigate } from "../../lib/route";
import { Panel } from "../shell/Panel";
import { hostOf, trimSiteSuffix } from "./capture";

const today = () => new Date().toISOString().slice(0, 10);
const BARE_URL = /^https?:\/\/\S+$/i;

/** What the box holds: a bare link is sent as url, anything else as the ad text (with the page link, if one came). */
export function captureBody(box: string, pageUrl: string, pageTitle: string) {
  const v = box.trim();
  if (BARE_URL.test(v)) return { url: v, ...(pageTitle && v === pageUrl ? { title: pageTitle } : {}) };
  return { ...(pageUrl ? { url: pageUrl } : {}), text: v, ...(pageTitle ? { title: pageTitle } : {}) };
}

/**
 * JR-45: one box for a link or pasted ad text. Also the landing of the bookmarklet (#/capture?u=&t=&s=) and the
 * Android share target. The api reads title and company; the added job opens straight in Tailor. Owner only: the
 * api answers 403 in the sandbox, so the sheet says so instead of offering a save that cannot work.
 */
export function CaptureSheet({ query }: { query?: Record<string, string> }) {
  const { role, sandbox, jobsApi, signIn } = useSession();
  const pageUrl = query?.u ?? "";
  const pageTitle = trimSiteSuffix(query?.t ?? "");
  const [box, setBox] = useState(() => (query?.s ?? "").trim() || pageUrl);
  const [state, setState] = useState<"new" | "applied">("new");
  const [date, setDate] = useState(today);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string | null>(null);
  const boxId = useId();

  const save = async () => {
    if (!box.trim()) { setErr("Paste a job link or the ad text first."); return; }
    setBusy(true); setErr(null);
    try {
      const r = await jobsApi.captureJob({ ...captureBody(box, pageUrl, pageTitle), state, ...(state === "applied" ? { applied_at: date } : {}) });
      navigate("tailor", r.event_id);
    } catch (e) { setErr(e instanceof Error ? e.message : "That didn't work."); } finally { setBusy(false); }
  };

  let body;
  if (role === "loading") body = <p className="t-meta m-0">Checking your account.</p>;
  else if (role !== "owner") {
    body = sandbox
      ? <p className="t-body m-0">Adding jobs is for the owner account. It is not available in the sandbox.</p>
      : (
        <div className="flex flex-col gap-2">
          <p className="t-body m-0">Sign in to add this job to your apply queue.</p>
          <div><button type="button" className="btn t-tab" onClick={() => void signIn()}>Sign in to add this job</button></div>
        </div>
      );
  } else {
    body = (
      <form className="flex flex-col gap-3" onSubmit={(e) => { e.preventDefault(); void save(); }}>
        <label htmlFor={boxId} className="t-label">Job link or ad text</label>
        <textarea id={boxId} className="field t-body w-full" rows={6} value={box} onChange={(e) => setBox(e.target.value)}
          placeholder="https://boards.greenhouse.io/... or paste the whole ad" />
        <p className="t-meta m-0">
          Greenhouse, Lever, Ashby and Workable links are read from the company's job board. For any other site, paste the ad text.
          {pageUrl && <> From <span className="t-data">{hostOf(pageUrl)}</span>.</>}
        </p>
        <fieldset className="m-0 flex flex-wrap items-center gap-3 border-0 p-0">
          <legend className="t-eyebrow">Status</legend>
          <label className="flex items-center gap-1 t-body"><input type="radio" name="cap-state" checked={state === "new"} onChange={() => setState("new")} />New</label>
          <label className="flex items-center gap-1 t-body"><input type="radio" name="cap-state" checked={state === "applied"} onChange={() => setState("applied")} />Applied</label>
        </fieldset>
        {state === "applied" && (
          <label className="flex flex-col gap-1">
            <span className="t-eyebrow">Applied on</span>
            <input type="date" className="field t-data" value={date} max={today()} onChange={(e) => setDate(e.target.value)} />
          </label>
        )}
        <div><button type="submit" className="btn t-tab" disabled={busy}>{busy ? "Adding" : "Add and open in Tailor"}</button></div>
        {err && <p className="t-meta m-0 text-fault" role="alert">{err}</p>}
      </form>
    );
  }
  return (
    <div className="bench no-dock">
      <Panel area="a-stage" title="Add a job"><div className="p-4">{body}</div></Panel>
    </div>
  );
}
