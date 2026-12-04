import { useEffect, useState } from "react";
import type { GapAnswer } from "../../lib/jobtypes";
import { sounds as cues } from "../../lib/spaceship/sounds";
import { useJobs } from "./JobRadar";

/**
 * Cover v5: the answers the owner gave to gap questions ("Have you done X? Where?"). Letters use them as evidence,
 * marked "from your answer". Kept apart from the CV (profile_evidence), deleted with the profile, and here the owner
 * reads and deletes them one by one or all at once.
 */
export function GapAnswersSection() {
  const { api } = useJobs();
  const [rows, setRows] = useState<GapAnswer[] | null>(null);
  const [err, setErr] = useState<string | null>(null);
  useEffect(() => {
    let off = false;
    api.gapAnswers().then((r) => { if (!off) setRows(r); }, () => { if (!off) setErr("Could not load your answers."); });
    return () => { off = true; };
  }, [api]);
  const x = () => innerWidth / 2;
  const drop = async (id?: string) => {
    try {
      await api.deleteGapAnswer(id);
      cues.reject(x());
      setRows((r) => (id ? (r ?? []).filter((a) => a.id !== id) : []));
    } catch { cues.limitReached(x()); setErr("Could not delete. Try again."); }
  };
  return (
    <section aria-label="Your answers" className="flex flex-col gap-2">
      <p className="t-meta m-0">Answers to "Have you done…?" questions on cover letters. Letters use them like CV lines, marked "from your answer".</p>
      {err && <p className="t-meta m-0" role="alert">{err}</p>}
      {rows === null && !err ? <p className="t-meta m-0" role="status">Loading…</p> : rows && rows.length === 0 ? <p className="t-meta m-0">No answers yet.</p> : null}
      {rows && rows.length > 0 && (
        <>
          <ul className="m-0 flex list-none flex-col gap-2 p-0">
            {rows.map((a) => (
              <li key={a.id} className="flex flex-col gap-1">
                <span className="t-meta">{a.requirement}{a.section ? ` · ${a.section}` : ""}</span>
                <span className="t-body">{a.text}</span>
                <button type="button" className="linkbtn t-meta self-start" onClick={() => void drop(a.id)} aria-label={`Delete answer: ${a.text}`}>Delete</button>
              </li>
            ))}
          </ul>
          <button type="button" className="btn ghost t-tab self-start" onClick={() => void drop()}>Delete all answers</button>
        </>
      )}
    </section>
  );
}
