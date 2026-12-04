import { Help } from "../bits/Help";
import { useEffect, useId, useState } from "react";
import { NO_FACTS, type Facts } from "../../lib/jobtypes";
import { useJobs } from "./JobRadar";

const list = (s: string): string[] | null => { const xs = s.split(/[,\n]/).map((x) => x.trim().toLowerCase()).filter(Boolean); return xs.length ? xs : null; };
const text = (xs: string[] | null) => (xs ?? []).join(", ");

/** JR-60 "About you": the facts an ad's must-haves are checked against. Asked, stored privately, never read off the CV; blank = not answered, which never blocks a job. */
export function AboutYou() {
  const { api } = useJobs();
  const base = useId();
  const [f, setF] = useState<Facts | null>(null);
  const [rtw, setRtw] = useState(""), [langs, setLangs] = useState(""), [nat, setNat] = useState(""), [clr, setClr] = useState("");
  const [msg, setMsg] = useState("");
  const fill = (x: Facts) => { setF(x); setRtw(text(x.right_to_work)); setLangs(text(x.languages)); setNat(text(x.nationalities)); setClr(text(x.clearances)); };
  useEffect(() => { let on = true; api.getFacts().then((x) => on && fill(x)).catch(() => on && fill({ ...NO_FACTS })); return () => { on = false; }; }, [api]);
  if (!f) return <p className="t-meta m-0" role="status">Loading.</p>;
  const set = <K extends keyof Facts>(k: K, v: Facts[K]) => setF({ ...f, [k]: v });
  const save = async (e: React.FormEvent) => {
    e.preventDefault();
    setMsg("Saving…");
    try {
      const saved = await api.putFacts({ ...f, right_to_work: list(rtw), languages: list(langs), nationalities: list(nat), clearances: list(clr) });
      fill(saved); setMsg("Saved. Jobs are checked against this.");
    } catch (err) { setMsg(err instanceof Error ? `Not saved: ${err.message}` : "Not saved"); }
  };
  const id = (n: string) => `${base}-${n}`;
  return (
    <form className="flex flex-col gap-3" aria-labelledby={id("h")} onSubmit={save}>
      <div className="flex flex-col gap-1">
        <h3 id={id("h")} className="t-eyebrow m-0">About you</h3>
        <p className="t-meta m-0">Private, used only to check what each ad needs.<Help label="About you">Never shown anywhere else. Leave a box blank and that check is skipped, never counted against you.</Help></p>
      </div>
      <div className="flex flex-col gap-1"><label htmlFor={id("lvl")} className="t-eyebrow">Degree</label>
        <select id={id("lvl")} className="field" value={f.degree_level} onChange={(e) => set("degree_level", e.target.value as Facts["degree_level"])}>
          <option value="">Not answered</option><option value="bachelor">Bachelor's</option><option value="master">Master's</option><option value="phd">PhD</option></select></div>
      <div className="flex flex-col gap-1"><label htmlFor={id("sub")} className="t-eyebrow">Subject</label>
        <input id={id("sub")} className="field" maxLength={120} value={f.degree_subject} onChange={(e) => set("degree_subject", e.target.value)} placeholder="e.g. computer science" /></div>
      <div className="flex gap-2">
        <div className="flex min-w-0 flex-1 flex-col gap-1"><label htmlFor={id("cls")} className="t-eyebrow">Class</label>
          <select id={id("cls")} className="field" value={f.degree_class} onChange={(e) => set("degree_class", e.target.value as Facts["degree_class"])}>
            <option value="">Not answered</option><option value="first">First</option><option value="2:1">2:1</option><option value="2:2">2:2</option></select></div>
        <div className="flex min-w-0 flex-1 flex-col gap-1"><label htmlFor={id("yr")} className="t-eyebrow">Graduation year</label>
          <input id={id("yr")} className="field" inputMode="numeric" value={f.grad_year || ""} onChange={(e) => set("grad_year", Number(e.target.value.replace(/\D/g, "").slice(0, 4)) || 0)} placeholder="e.g. 2026" /></div>
      </div>
      <div className="flex flex-col gap-1"><label htmlFor={id("exp")} className="t-eyebrow">Years of experience</label>
        <input id={id("exp")} className="field" inputMode="numeric" value={f.years_experience ?? ""} onChange={(e) => { const d = e.target.value.replace(/\D/g, "").slice(0, 2); set("years_experience", d === "" ? null : Number(d)); }} placeholder="0 counts as an answer" /></div>
      <div className="flex flex-col gap-1"><label htmlFor={id("rtw")} className="t-label">Right to work without sponsorship</label>
        <input id={id("rtw")} className="field" value={rtw} onChange={(e) => setRtw(e.target.value)} placeholder="country codes, e.g. gb, ie" /></div>
      <div className="flex flex-col gap-1"><label htmlFor={id("spons")} className="t-eyebrow">Need visa sponsorship</label>
        <select id={id("spons")} className="field" value={f.needs_sponsorship === null ? "" : f.needs_sponsorship ? "yes" : "no"} onChange={(e) => set("needs_sponsorship", e.target.value === "" ? null : e.target.value === "yes")}>
          <option value="">Not answered</option><option value="no">No</option><option value="yes">Yes</option></select></div>
      <div className="flex flex-col gap-1"><label htmlFor={id("nat")} className="t-eyebrow">Nationality</label>
        <input id={id("nat")} className="field" value={nat} onChange={(e) => setNat(e.target.value)} placeholder="british, eu, us" /></div>
      <div className="flex flex-col gap-1"><label htmlFor={id("clr")} className="t-eyebrow">Security clearance held</label>
        <input id={id("clr")} className="field" value={clr} onChange={(e) => setClr(e.target.value)} placeholder="sc, dv, bpss, ctc, ts" /></div>
      <div className="flex flex-col gap-1"><label htmlFor={id("lang")} className="t-eyebrow">Languages you speak</label>
        <input id={id("lang")} className="field" value={langs} onChange={(e) => setLangs(e.target.value)} placeholder="e.g. english, swedish" /></div>
      <div className="flex flex-wrap items-center gap-2"><button type="submit" className="btn primary t-tab">Save answers</button><p className="t-meta m-0" role="status">{msg}</p></div>
    </form>
  );
}
