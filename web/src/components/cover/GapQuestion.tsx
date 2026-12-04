import { useState } from "react";
import { ApiRequestError } from "../../lib/api";
import { ANSWER_MAX, askOf, sectionsOf } from "../../lib/gapanswers";
import { sounds as cues } from "../../lib/spaceship/sounds";
import type { JobsApi } from "../../lib/jobs";
import { useJobsMaybe } from "../jobs/JobRadar";

/**
 * Cover v5: one question on a requirement the CV does not show. The answer (at most 280 characters, and optionally
 * which role or project from the CV) is kept with the profile and becomes evidence for this and later letters,
 * marked "from your answer". It goes only where CV lines go: the same redacted model calls. View or delete it in Profile.
 */
export function GapQuestion({ requirement, api: given, sections: givenSections }: {
  requirement: string;
  /** Without these the Job Radar's own are used; outside it (a writer on its own) there is no question. */
  api?: Pick<JobsApi, "putGapAnswer">; sections?: string[];
}) {
  const jobs = useJobsMaybe();
  const ctx = given ? { api: given } : jobs;
  const [open, setOpen] = useState(false);
  const [text, setText] = useState("");
  const [section, setSection] = useState("");
  const [state, setState] = useState<{ busy?: boolean; saved?: boolean; err?: string }>({});
  if (!ctx) return null;
  const sections = givenSections ?? (jobs?.profile.state === "ready" ? sectionsOf(jobs.profile.data) : []);
  const ask = askOf(requirement);
  const x = () => innerWidth / 2;
  if (state.saved) return <p className="t-meta m-0" role="status">Saved. Letters from now on can use it, marked "from your answer". View or delete it in Profile.</p>;
  if (!open) {
    return <button type="button" className="linkbtn t-meta self-start" onClick={() => { cues.unlock(x()); setOpen(true); }}
      aria-label={`Answer: ${ask}`}>{ask}</button>;
  }
  const save = async () => {
    setState({ busy: true });
    try {
      await ctx.api.putGapAnswer({ text: text.trim(), requirement, ...(section ? { section } : {}) });
      cues.accept(x());
      setState({ saved: true });
    } catch (e) {
      cues.limitReached(x());
      setState({ err: e instanceof ApiRequestError && e.code === "invalid" ? e.message : "Could not save the answer. Try again." });
    }
  };
  return (
    <form className="flex flex-col gap-2" aria-label={ask} onSubmit={(e) => { e.preventDefault(); void save(); }}>
      <label className="t-meta flex flex-col gap-1">{ask}
        <textarea className="input" rows={2} maxLength={ANSWER_MAX} value={text} onChange={(e) => setText(e.target.value)}
          placeholder="One or two lines: what you did, and where." />
      </label>
      <span className="t-meta" aria-live="polite">{text.length} / {ANSWER_MAX}</span>
      {sections.length > 0 && (
        <label className="t-meta flex flex-col gap-1">Which role or project (optional)
          <select className="input" value={section} onChange={(e) => setSection(e.target.value)}>
            <option value="">Not tied to one</option>
            {sections.map((s) => <option key={s} value={s}>{s}</option>)}
          </select>
        </label>
      )}
      {state.err && <p className="t-meta m-0" role="alert">{state.err}</p>}
      <span className="flex gap-2">
        <button type="submit" className="btn t-tab" disabled={state.busy || !text.trim()}>Save answer</button>
        <button type="button" className="btn ghost t-tab" onClick={() => { cues.reject(x()); setOpen(false); setText(""); }}>Cancel</button>
      </span>
    </form>
  );
}
