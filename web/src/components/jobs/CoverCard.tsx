import { useEffect, useRef, useState } from "react";
import { flushSync } from "react-dom";
import type { JobEvent } from "../../lib/jobtypes";
import type { CoverOutline } from "../../lib/cover";
import { useReducedMotionPref } from "../../lib/theme";
import { TextType } from "../fx/TextType";
import { useJobs } from "./JobRadar";

/** The saved letter's first words per job, fetched once (the writer saves the letter on the application). */
const openings = new Map<string, Promise<string>>();
const WORDS = 28;
/** Cover v4 D1: the outline a job with no letter would be written from, fetched once (the embedder, no model call). */
const outlines = new Map<string, Promise<CoverOutline | null>>();
/** The writer may have written or changed the letter: the card reads both again. */
export function forgetCoverCard(eventId: string) { openings.delete(eventId); outlines.delete(eventId); }
const short = (t: string, n = 60) => (t.length > n ? `${t.slice(0, n).replace(/\s+\S*$/, "")}…` : t);

/**
 * The overview's way into the cover writer (QA 1530: the preview read as faint, cut-off grey text). It says what the
 * writer does in one line, types the saved letter's opening in readable ink (or says none is written yet), and opens
 * the writer on click with a view transition: the card grows into the stage (named `cover-grow` on both).
 */
export function CoverCard({ eventId, job, onOpen }: { eventId: string; job: JobEvent; onOpen(): void }) {
  const { api } = useJobs();
  const [opening, setOpening] = useState<string | null>(null);
  const [plan, setPlan] = useState<CoverOutline | null>(null);
  const reduce = useReducedMotionPref();
  const card = useRef<HTMLButtonElement>(null);
  useEffect(() => {
    let live = true;
    let got = openings.get(eventId);
    if (!got) {
      got = api.tailoring(eventId).then((t) => (t.cover?.text ?? "").split(/\s+/).filter(Boolean).slice(0, WORDS).join(" "), () => "");
      openings.set(eventId, got);
    }
    setOpening(null);
    setPlan(null);
    void got.then((o) => { if (live) setOpening(o); });
    // An outline read earlier on this page shows at once; otherwise it waits for the owner's intent (askPlan).
    void outlines.get(eventId)?.then((p) => { if (live && p?.outline.length) setPlan(p); });
    return () => { live = false; };
  }, [api, eventId]);
  // Only on hover or focus: the Jobs page sends nothing but reads while the owner looks (an outline builds the job's
  // axes on the embedder the first time).
  const askPlan = () => {
    if (opening !== "" || plan || !api.coverOutline) return;
    let out = outlines.get(eventId);
    if (!out) { out = api.coverOutline(eventId).catch(() => null); outlines.set(eventId, out); }
    const id = eventId;
    void out.then((p) => { if (id === eventId && p?.outline.length) setPlan(p); });
  };
  const open = () => {
    const doc = document as Document & { startViewTransition?(f: () => void): unknown };
    if (reduce || typeof doc.startViewTransition !== "function" || !card.current) { onOpen(); return; }
    card.current.style.viewTransitionName = "cover-grow";
    doc.startViewTransition(() => { flushSync(onOpen); });
  };
  return (
    <button ref={card} type="button" className="cover-card" aria-label="Open the cover note" onClick={open} onPointerEnter={askPlan} onFocus={askPlan}>
      <span className="ov-eyebrow">Cover note</span>
      <span className="ov-text">A cover letter written from this job and your CV; steer it live.</span>
      <span className="cover-card-text">
        {opening === null ? <span className="text-soft">Reading…</span>
          : opening ? <TextType text={`${opening}…`} ms={18} />
          : <><span className="text-soft">Not written yet. </span>Application for {job.title}{job.company?.name ? ` at ${job.company.name}` : ""}.</>}
      </span>
      {plan && (
        <span className="cover-card-plan flex flex-col gap-1" aria-label="Outline">
          <span className="ov-eyebrow">Outline</span>
          {plan.outline.map((p, i) => (
            <span key={i} className="t-meta block"><span className="pill match">{p.requirement}</span> {short(p.bullets[0]?.text ?? "")}</span>
          ))}
        </span>
      )}
      <span className="cover-card-go t-tab">Write note <span aria-hidden="true">›</span></span>
    </button>
  );
}
