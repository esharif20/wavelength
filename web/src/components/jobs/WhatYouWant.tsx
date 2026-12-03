import { Help } from "../bits/Help";
import { useId, useState } from "react";
import type { OwnSpoke } from "../../lib/jobtypes";
import { Close } from "../shell/Icons";
import { RoleChips } from "./RoleChips";
import { SpokeChips } from "./SpokeChips";
import { useJobs } from "./JobRadar";
import { NEW_SPOKE_WEIGHT } from "./InboxView";

/** A short list of phrases the owner types: one chip each, an input to add, an error line. */
function Phrases({ label, noun, items, max, placeholder, hint, onAdd, onRemove }: {
  label: string; noun: string; items: { key: string; text: string }[]; max: number; placeholder: string; hint: string;
  onAdd(text: string): Promise<void>; onRemove(key: string): Promise<void>;
}) {
  const id = useId();
  const [draft, setDraft] = useState("");
  const [err, setErr] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const text = draft.trim().replace(/\s+/g, " ");
  const add = async () => {
    if (text.length < 2 || text.length > 40) { setErr("2 to 40 characters."); return; }
    if (items.some((x) => x.text.toLowerCase() === text.toLowerCase())) { setErr("That one is already there."); return; }
    if (items.length >= max) { setErr(`Up to ${max}. Remove one to add another.`); return; }
    setBusy(true); setErr(null);
    try { await onAdd(text); setDraft(""); } catch (e) { setErr(e instanceof Error ? e.message : "Couldn't add it."); } finally { setBusy(false); }
  };
  return (
    <div role="group" aria-label={label} className="flex flex-col gap-1">
      <div className="flex flex-wrap items-center gap-1">
        <span className="t-label mr-1">{label}</span>
        {items.map((x) => (
          <span key={x.key} className="chip t-tab is-on inline-flex items-center gap-1">{x.text}
            <button type="button" className="inline-flex cursor-pointer items-center border-0 bg-transparent p-0" style={{ color: "inherit" }} aria-label={`Remove ${noun} ${x.text}`}
              onClick={() => { setErr(null); void onRemove(x.key).catch((e) => setErr(e instanceof Error ? e.message : "Couldn't remove it.")); }}><Close size={12} /></button>
          </span>
        ))}
        {items.length === 0 && <span className="t-meta">{hint}</span>}
      </div>
      <form className="flex gap-2" onSubmit={(e) => { e.preventDefault(); void add(); }}>
        <label htmlFor={id} className="sr-only">Add {noun}</label>
        <input id={id} className="field min-w-0 flex-1" value={draft} maxLength={40} disabled={busy} placeholder={placeholder} onChange={(e) => { setDraft(e.target.value); setErr(null); }} />
        <button type="submit" className="btn ghost t-tab" disabled={busy || !text}>Add</button>
      </form>
      {err && <p className="t-meta text-fault m-0" role="alert">{err}</p>}
    </div>
  );
}

/** JR-59 "What you want": role types, interests (own spokes), what to avoid, and skills to learn, in one place. */
export function WhatYouWant() {
  const { api, profile, setProfile } = useJobs();
  const p = profile.state === "ready" ? profile.data : null;
  if (!p) return null;
  const refresh = async () => setProfile(await api.getProfile());
  const avoid: OwnSpoke[] = p.avoid ?? [];
  const learn = p.learn ?? [];
  return (
    <section aria-labelledby="want-title" className="flex flex-col gap-3">
      <div className="flex flex-col gap-1">
        <h3 id="want-title" className="t-label m-0">What you want<Help label="What you want">Interests pull jobs up. Avoid phrases fold matching jobs away, counted, never deleted. Skills to learn add a note to jobs that use them.</Help></h3>
      </div>
      <RoleChips label="Role types" value={p.rules?.role_types ?? []} onChange={(v) => void api.patchProfile({ rules: { ...p.rules, role_types: v } }).then((r) => setProfile(r.profile))} />
      <SpokeChips own={p.own_spokes ?? []} preview={(l) => api.previewSpoke(l)}
        onAdd={async (label) => { const { spoke } = await api.addSpoke(label); const r = await api.patchProfile({ weights: { ...p.weights, [spoke.id]: NEW_SPOKE_WEIGHT } }); setProfile(r.profile); }}
        onRemove={async (id) => { await api.removeSpoke(id); await refresh(); }} />
      <Phrases label="Avoid" noun="avoid phrase" max={8} placeholder="e.g. gambling, defence" hint="nothing avoided"
        items={avoid.map((a) => ({ key: a.id, text: a.label }))} onAdd={async (t) => { await api.addAvoid(t); await refresh(); }} onRemove={async (id) => { await api.removeAvoid(id); await refresh(); }} />
      <Phrases label="Skills to learn" noun="skill" max={20} placeholder="e.g. Rust" hint="none yet"
        items={learn.map((s) => ({ key: s, text: s }))} onAdd={async (t) => { await api.putLearn([...learn, t]); await refresh(); }} onRemove={async (k) => { await api.putLearn(learn.filter((x) => x !== k)); await refresh(); }} />
    </section>
  );
}
