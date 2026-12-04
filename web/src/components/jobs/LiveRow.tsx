import { useState } from "react";
import { ApiRequestError } from "../../lib/api";
import type { JobsApi } from "../../lib/jobs";
import type { SteerResult } from "../../lib/jobtypes";
import { sounds } from "../../lib/sound/sounds";
import { draftBlocked, steerWhy } from "../../lib/tailorv2";

/**
 * Tailor v2's live row under one bullet: "Aim at <requirement>" or "Shorter", written on Cerebras and checked (the
 * local guard, then a claim check on Gemini). Accept stays disabled until both checks clear. Never counts as a letter.
 */
export function LiveRow({ api, eventId, bulletId, n, requirement, reqLabel, snd, onAccept }: {
  api: Pick<JobsApi, "steer">; eventId: string; bulletId: string; n: number;
  /** The requirement to aim at (the lit meter, else the bullet's first), or null when the job lists none. */
  requirement: number | null; reqLabel: string;
  snd(play: (x: number) => void): void;
  onAccept(text: string): void;
}) {
  const [s, setS] = useState<{ busy: boolean; res?: SteerResult; err?: string }>({ busy: false });
  const ask = async (mode: "steer" | "shorten") => {
    snd(sounds.spawn);
    setS({ busy: true });
    try {
      const res = await api.steer(eventId, bulletId, mode === "steer" ? requirement ?? 0 : 0, mode);
      setS({ busy: false, res });
      snd(draftBlocked(res.guard) ? sounds.rejected : sounds.landed);
    } catch (e) {
      setS({ busy: false, err: steerWhy(e instanceof ApiRequestError ? e.code : "") });
      snd(sounds.limit);
    }
  };
  const blocked = s.res ? draftBlocked(s.res.guard) : null;
  const short = reqLabel.split(/\s+/).slice(0, 6).join(" ");
  return (
    <div className="tv3-live" aria-label={`Live rewrite for bullet ${n}`} role="group">
      <span className="tv3-ctl-acts">
        {requirement !== null && (
          <button type="button" className="linkbtn t-meta" disabled={s.busy} onClick={() => ask("steer")}
            aria-label={`Rewrite bullet ${n} toward: ${reqLabel}`}>Aim at "{short}"</button>
        )}
        <button type="button" className="linkbtn t-meta" disabled={s.busy} onClick={() => ask("shorten")}
          aria-label={`Shorten bullet ${n}`}>Shorter</button>
        {s.busy && <span className="t-meta" role="status">Writing on the fast model…</span>}
      </span>
      {s.err && <p className="t-meta m-0" role="status">{s.err}</p>}
      {s.res && (
        <div className="tv3-draft">
          <p className="t-body m-0" aria-label={`Live draft for bullet ${n}`}>{s.res.draft}</p>
          <p className="t-meta m-0" role="status">
            {blocked ? `Not offered: ${blocked}.` : "Checked: no new facts, claims backed by your CV."} Fast draft (Cerebras).
          </p>
          <span className="tv3-ctl-acts">
            <button type="button" className="btn t-tab" disabled={!!blocked}
              onClick={() => { snd(sounds.accept); onAccept(s.res!.draft); setS({ busy: false }); }}
              aria-label={`Accept live draft for bullet ${n}`}>Accept</button>
            <button type="button" className="btn ghost t-tab" onClick={() => { snd(sounds.reject); setS({ busy: false }); }}
              aria-label={`Discard live draft for bullet ${n}`}>Discard</button>
          </span>
        </div>
      )}
    </div>
  );
}
