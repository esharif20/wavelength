import { useId, useState } from "react";
import { Close } from "../shell/Icons";

export const MAX_INTERESTS = 8;

/**
 * JR-58: the owner's interests as free phrases (2 to 60 characters, up to 8), added and removed as chips. `counts`
 * (jobs in today's list per phrase) is shown where the inbox is in view. Saving is the caller's: it gets the whole list.
 */
export function InterestsEditor({ value, onChange, counts, total, disabled }: {
  value: string[]; onChange(next: string[]): Promise<void> | void; counts?: Record<string, number>; total?: number; disabled?: boolean;
}) {
  const id = useId();
  const [draft, setDraft] = useState("");
  const [err, setErr] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const save = async (next: string[]) => {
    setBusy(true); setErr(null);
    try { await onChange(next); return true; }
    catch (e) { setErr(e instanceof Error ? e.message : "Not saved."); return false; }
    finally { setBusy(false); }
  };
  const add = async () => {
    const phrase = draft.trim().replace(/\s+/g, " ");
    if (!phrase) return;
    if (phrase.length < 2 || phrase.length > 60) { setErr("An interest is 2 to 60 characters."); return; }
    if (value.some((v) => v.toLowerCase() === phrase.toLowerCase())) { setErr("That one is already there."); return; }
    if (value.length >= MAX_INTERESTS) { setErr(`Up to ${MAX_INTERESTS} interests. Remove one to add another.`); return; }
    if (await save([...value, phrase])) setDraft("");
  };
  return (
    <div role="group" aria-label="Interests" className="flex flex-col gap-1">
      <div className="flex flex-wrap items-center gap-1">
        <span className="t-label mr-1">Interests</span>
        {value.map((v) => (
          <span key={v} className="chip t-tab is-on inline-flex items-center gap-1">
            {v}{counts && <span className="t-data" title="Jobs in today's list near this interest">{counts[v] ?? 0}</span>}
            <button type="button" className="inline-flex cursor-pointer items-center border-0 bg-transparent p-0" style={{ color: "inherit" }} aria-label={`Remove interest ${v}`} disabled={disabled || busy} onClick={() => void save(value.filter((x) => x !== v))}><Close size={12} /></button>
          </span>
        ))}
        {value.length === 0 && <span className="t-meta">none yet: add what you want to work on</span>}
      </div>
      <form className="flex gap-2" onSubmit={(e) => { e.preventDefault(); void add(); }}>
        <label htmlFor={id} className="sr-only">Add an interest</label>
        <input id={id} className="field min-w-0 flex-1" value={draft} maxLength={60} disabled={disabled || busy} placeholder="e.g. robotics software, compilers"
          onChange={(e) => { setDraft(e.target.value); setErr(null); }} />
        <button type="submit" className="btn ghost t-tab" disabled={disabled || busy || !draft.trim()}>Add</button>
      </form>
      {total !== undefined && value.length > 0 && <p className="t-meta m-0" aria-live="polite"><span className="t-num text-ink-strong">{total}</span> {total === 1 ? "job" : "jobs"} in your list match an interest</p>}
      {err && <p className="t-meta text-fault m-0" role="alert">{err}</p>}
    </div>
  );
}
