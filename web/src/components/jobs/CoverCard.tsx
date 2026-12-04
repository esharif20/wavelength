import { useEffect, useRef, useState } from "react";
import { flushSync } from "react-dom";
import type { JobEvent } from "../../lib/jobtypes";
import { useReducedMotionPref } from "../../lib/theme";
import { TextType } from "../fx/TextType";
import { useJobs } from "./JobRadar";

/** The saved letter's first words per job, fetched once (the writer saves the letter on the application). */
const openings = new Map<string, Promise<string>>();
const WORDS = 28;

/**
 * The overview's way into the cover writer (QA 1530: the preview read as faint, cut-off grey text). It says what the
 * writer does in one line, types the saved letter's opening in readable ink (or says none is written yet), and opens
 * the writer on click with a view transition: the card grows into the stage (named `cover-grow` on both).
 */
export function CoverCard({ eventId, job, onOpen }: { eventId: string; job: JobEvent; onOpen(): void }) {
  const { api } = useJobs();
  const [opening, setOpening] = useState<string | null>(null);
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
    void got.then((o) => { if (live) setOpening(o); });
    return () => { live = false; };
  }, [api, eventId]);
  const open = () => {
    const doc = document as Document & { startViewTransition?(f: () => void): unknown };
    if (reduce || typeof doc.startViewTransition !== "function" || !card.current) { onOpen(); return; }
    card.current.style.viewTransitionName = "cover-grow";
    doc.startViewTransition(() => { flushSync(onOpen); });
  };
  return (
    <button ref={card} type="button" className="cover-card" aria-label="Open the cover note" onClick={open}>
      <span className="ov-eyebrow">Cover note</span>
      <span className="ov-text">A cover letter written from this job and your CV; steer it live.</span>
      <span className="cover-card-text">
        {opening === null ? <span className="text-soft">Reading…</span>
          : opening ? <TextType text={`${opening}…`} ms={18} />
          : <><span className="text-soft">Not written yet. </span>Application for {job.title}{job.company?.name ? ` at ${job.company.name}` : ""}.</>}
      </span>
      <span className="cover-card-go t-tab">Write note <span aria-hidden="true">›</span></span>
    </button>
  );
}
