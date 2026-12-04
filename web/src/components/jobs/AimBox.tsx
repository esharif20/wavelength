import { Help } from "../bits/Help";
import { startTransition, useId, useRef, useState } from "react";
import type { AimChip, AimProposal, SpokePreview } from "../../lib/jobtypes";
import { TIERS, type TierId } from "../../lib/aim";
import { ROLE_LABEL, type RoleType } from "../../lib/roletype";

/** What one proposed chip will be saved as, if the owner adds it. */
interface Choice { tier: TierId; wide: boolean; state: "idle" | "adding" | "added" | "failed" }

function PreviewLine({ p }: { p: SpokePreview }) {
  if (p.count === 0) return <>No jobs over your bar yet.</>;
  return <><span className="t-num text-ink-strong">{p.count}</span> {p.count === 1 ? "job" : "jobs"} over your bar{p.titles.length ? `: ${p.titles.join(" · ")}` : ""}</>;
}

function ChipRow({ c, choice, set, onAdd }: { c: AimChip; choice: Choice; set(c: Choice): void; onAdd(): void }) {
  const shown = choice.wide && c.expansion ? c.expansion : c;
  return (
    <li aria-label={c.label} className="flex flex-col gap-1 border-b py-2" style={{ borderColor: "var(--line-soft)" }}>
      <div className="flex flex-wrap items-center gap-2">
        <span className="chip t-tab is-on">{c.label}</span>
        {shown.text !== c.label && <span className="t-meta">reads as {shown.text}</span>}
        <span className="ml-auto inline-flex gap-1" role="group" aria-label={`How much you want ${c.label}`}>
          {TIERS.map((t) => (
            <button key={t.id} type="button" className={`chip t-tab${choice.tier === t.id ? " is-on" : ""}`} aria-pressed={choice.tier === t.id}
              disabled={c.exists || choice.state === "added"} onClick={() => set({ ...choice, tier: t.id })}>{t.label}</button>
          ))}
        </span>
      </div>
      <p className="t-meta m-0"><PreviewLine p={shown.preview} /></p>
      {c.expansion && (
        <p className="t-meta m-0">
          {!choice.wide && "Few jobs. "}
          <button type="button" className="linkbtn t-meta" aria-pressed={choice.wide} disabled={choice.state === "added"} onClick={() => set({ ...choice, wide: !choice.wide })}>
            {choice.wide ? `Back to just “${c.label}”` : `Widen to ${c.expansion.text} (${c.expansion.preview.count})`}
          </button>
        </p>
      )}
      <div className="flex items-center gap-2">
        {c.exists ? <span className="t-meta">Already added</span>
          : c.blocked ? <span className="t-meta">{c.blocked}</span>
          : choice.state === "added" ? <span className="t-meta">Added</span>
          : <button type="button" className="btn ghost t-tab" aria-label={`Add ${c.label}`} disabled={choice.state === "adding"} onClick={onAdd}>Add</button>}
        {choice.state === "failed" && <span className="t-meta text-fault" role="alert">Couldn't add it.</span>}
      </div>
    </li>
  );
}

/**
 * The aim as a sentence: the owner says what they are open to and the api proposes interest chips (each with a tier,
 * the Steer dial's own number, and the preview over their bar) and role types. Nothing saves until a chip's Add or a
 * role type's Allow is pressed.
 */
export function AimBox({ propose, onAdd, onAllowRole, allowed }: {
  propose(text: string): Promise<AimProposal>;
  onAdd(label: string, text: string, weight: number): Promise<void>;
  onAllowRole(type: string): Promise<void>;
  /** The role types allowed now; empty allows every type. */
  allowed: string[];
}) {
  const id = useId();
  const [text, setText] = useState("");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string | null>(null);
  const [res, setRes] = useState<AimProposal | null>(null);
  const [choices, setChoices] = useState<Choice[]>([]);
  const [roles, setRoles] = useState<Record<string, "adding" | "added">>({});
  const busyRef = useRef(false);
  // The Propose click was one 52 ms task at 6x CPU (lag trace, 2026-12-04): disabling the focused button and the box
  // moved focus to the body (a page restyle), and the request started inside the click. Now the click only marks the
  // box busy (read-only, the button aria-disabled, so focus stays); the request starts after the next paint and its
  // answer renders as a transition.
  const run = () => {
    const t = text.trim();
    if (!t || busyRef.current) return;
    busyRef.current = true;
    setBusy(true); setErr(null);
    requestAnimationFrame(() => setTimeout(() => {
      propose(t).then((r) => startTransition(() => {
        setRes(r); setRoles({});
        setChoices(r.chips.map((c) => ({ tier: c.tier, wide: false, state: "idle" })));
      }), (e) => setErr(e instanceof Error ? e.message : "Couldn't read that.")).finally(() => { busyRef.current = false; setBusy(false); });
    }, 0));
  };
  const setAt = (i: number, c: Choice) => setChoices((cs) => cs.map((x, j) => (j === i ? c : x)));
  const add = async (i: number) => {
    const c = res!.chips[i], ch = choices[i];
    setAt(i, { ...ch, state: "adding" });
    const t = ch.wide && c.expansion ? c.expansion.text : c.text;
    try { await onAdd(c.label, t, TIERS.find((x) => x.id === ch.tier)!.weight); setAt(i, { ...ch, state: "added" }); }
    catch { setAt(i, { ...ch, state: "failed" }); }
  };
  const allow = async (t: string) => {
    setRoles((r) => ({ ...r, [t]: "adding" }));
    try { await onAllowRole(t); setRoles((r) => ({ ...r, [t]: "added" })); } catch { setRoles((r) => { const n = { ...r }; delete n[t]; return n; }); setErr("Couldn't change role types."); }
  };
  const label = (t: string) => ROLE_LABEL[t as RoleType] ?? t;
  return (
    <div className="flex flex-col gap-2">
      <form className="flex flex-col gap-1" onSubmit={(e) => { e.preventDefault(); run(); }}>
        <span className="flex items-center"><label htmlFor={id} className="t-eyebrow">Open to</label><Help label="Open to">Say it in a sentence; we propose interests and role types. Nothing is saved until you add it.</Help></span>
        <div className="flex gap-2">
          <textarea id={id} rows={3} maxLength={500} className="field t-body min-w-0 flex-1 resize-none" value={text} readOnly={busy} aria-busy={busy}
            placeholder="e.g. AI engineering, open to FDE and data" onChange={(e) => setText(e.target.value)}
            onKeyDown={(e) => { if (e.key === "Enter" && !e.shiftKey) { e.preventDefault(); run(); } }} />
          <button type="submit" className="btn ghost t-tab self-start" aria-disabled={busy || undefined} disabled={!busy && !text.trim()}>Propose</button>
        </div>
      </form>
      {err && <p className="t-meta text-fault m-0" role="alert">{err}</p>}
      {res && res.chips.length === 0 && res.role_types.length === 0 && <p className="t-meta m-0">No phrases found. Separate them with commas.</p>}
      {res && res.chips.length > 0 && (
        <ul aria-label="Proposed interests" className="m-0 list-none p-0">
          {res.chips.map((c, i) => <ChipRow key={c.label} c={c} choice={choices[i]} set={(x) => setAt(i, x)} onAdd={() => void add(i)} />)}
        </ul>
      )}
      {res && res.role_types.length > 0 && (
        <div role="group" aria-label="Proposed role types" className="flex flex-wrap items-center gap-2">
          <span className="t-eyebrow">Role types</span>
          {res.role_types.map(({ type, on }) => (on || allowed.length === 0 || allowed.includes(type) || roles[type] === "added")
            ? <span key={type} className="t-meta">{label(type)} already allowed</span>
            : <button key={type} type="button" className="btn ghost t-tab" disabled={roles[type] === "adding"} onClick={() => void allow(type)}>Allow {label(type)}</button>)}
        </div>
      )}
      {res && res.notes.map((n) => <p key={n} className="t-meta m-0">{n}</p>)}
    </div>
  );
}
