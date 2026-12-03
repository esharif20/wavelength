import { useEffect, useId, useRef, useState } from "react";
import type { OwnSpoke, SpokePreview } from "../../lib/jobtypes";
import { Close } from "../shell/Icons";

export const MAX_PHRASES = 8;
/** The owner's own starting phrases, offered as one-tap chips while the list is empty. */
export const SUGGESTED = ["AI engineer", "forward deployed engineer", "AI engineering consultant", "robotics software engineer", "compiler engineer"];

/**
 * JR-58: the owner's interests ARE own spokes. Each phrase is a chip here and a draggable spoke on the radar. Typing shows
 * a debounced live preview (how many jobs, the top three titles) before anything is added; a stale reply is dropped when
 * the text has moved on.
 */
export function SpokeChips({ own, onAdd, onRemove, preview, disabled }: {
  own: OwnSpoke[]; onAdd(label: string): Promise<void>; onRemove(id: string): Promise<void>;
  preview(label: string): Promise<SpokePreview>; disabled?: boolean;
}) {
  const id = useId();
  const [draft, setDraft] = useState("");
  const [err, setErr] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [pv, setPv] = useState<{ label: string; r: SpokePreview } | null>(null);
  const [looking, setLooking] = useState(false);
  const seq = useRef(0);
  const text = draft.trim().replace(/\s+/g, " ");
  useEffect(() => {
    const n = ++seq.current;
    if (text.length < 3) { setPv(null); setLooking(false); return; }
    setLooking(true);
    const t = window.setTimeout(() => {
      preview(text).then((r) => { if (n === seq.current) { setPv({ label: text, r }); setLooking(false); } })
        .catch(() => { if (n === seq.current) { setPv(null); setLooking(false); } });
    }, 300);
    return () => window.clearTimeout(t);
  }, [text]); // eslint-disable-line react-hooks/exhaustive-deps
  const add = async () => {
    if (text.length < 2 || text.length > 40) { setErr("A phrase is 2 to 40 characters."); return; }
    if (own.some((s) => s.label.toLowerCase() === text.toLowerCase())) { setErr("That one is already there."); return; }
    if (own.length >= MAX_PHRASES) { setErr(`Up to ${MAX_PHRASES} phrases. Remove one to add another.`); return; }
    setBusy(true); setErr(null);
    try { await onAdd(text); setDraft(""); setPv(null); } catch (e) { setErr(e instanceof Error ? e.message : "Couldn't add it."); } finally { setBusy(false); }
  };
  const remove = async (s: OwnSpoke) => { setErr(null); try { await onRemove(s.id); } catch (e) { setErr(e instanceof Error ? e.message : "Couldn't remove it."); } };
  return (
    <div role="group" aria-label="Interests" className="flex flex-col gap-1">
      <div className="flex flex-wrap items-center gap-1">
        <span className="t-label mr-1">Interests</span>
        {own.map((s) => (
          <span key={s.id} className="chip t-tab is-on inline-flex items-center gap-1">
            {s.label}
            <button type="button" className="inline-flex cursor-pointer items-center border-0 bg-transparent p-0" style={{ color: "inherit" }}
              aria-label={`Remove interest ${s.label}`} disabled={disabled} onClick={() => void remove(s)}><Close size={12} /></button>
          </span>
        ))}
        {own.length === 0 && <span className="t-meta">none yet: add what you want to work on</span>}
      </div>
      <form className="flex gap-2" onSubmit={(e) => { e.preventDefault(); void add(); }}>
        <label htmlFor={id} className="sr-only">Add an interest</label>
        <input id={id} className="field min-w-0 flex-1" value={draft} maxLength={40} disabled={disabled || busy} placeholder="e.g. robotics software, compilers"
          onChange={(e) => { setDraft(e.target.value); setErr(null); }} />
        <button type="submit" className="btn ghost t-tab" disabled={disabled || busy || !text}>Add</button>
      </form>
      <div className="t-meta m-0 min-h-[1.5em]" aria-live="polite">
        {looking && !pv && "Looking…"}
        {pv && pv.label === text && (pv.r.count === 0 ? "No current jobs match that yet." : (
          <><span className="t-num text-ink-strong">{pv.r.count}</span> {pv.r.count === 1 ? "job" : "jobs"} match: {pv.r.titles.join(" · ")}</>
        ))}
      </div>
      {text.length >= 2 && !text.includes(" ") && <p className="t-meta m-0" role="note">One word matches loosely, try 2 to 4 words.</p>}
      {own.length === 0 && (
        <div className="flex flex-wrap items-center gap-1" role="group" aria-label="Suggested">
          <span className="t-label mr-1">Suggested</span>
          {SUGGESTED.map((s) => <button key={s} type="button" className="chip t-tab" disabled={disabled || busy} onClick={() => { setBusy(true); setErr(null); void onAdd(s).catch((e) => setErr(e instanceof Error ? e.message : "Couldn't add it.")).finally(() => setBusy(false)); }}>{s}</button>)}
        </div>
      )}
      {err && <p className="t-meta text-fault m-0" role="alert">{err}</p>}
    </div>
  );
}
