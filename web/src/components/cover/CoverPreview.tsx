import { useEffect, useRef, useState } from "react";
import { AUTOPLAY_WPS } from "../../lib/spaceship/writer";
import { draftFrame } from "../../lib/cover";
import type { JobEvent } from "../../lib/jobtypes";
import type { JobsApi } from "../../lib/jobsapi";
import { useJobs } from "../jobs/JobRadar";

/** Words a preview plays: about four lines of the letter's opening. */
const PREVIEW_WORDS = 40;
/** Saved openings by job, for this page: a preview costs one read per job, never a model call. */
const openings = new Map<string, Promise<string>>();

/** The owner was in the writer: the next preview of this job reads the saved letter again. */
export function forgetCoverPreview(eventId: string) {
  openings.delete(eventId);
}

function openingOf(api: Pick<JobsApi, "tailoring">, eventId: string) {
  let got = openings.get(eventId);
  if (!got) {
    got = api.tailoring(eventId).then((t) => (t.cover?.text ?? "").split(/\s+/).filter(Boolean).slice(0, PREVIEW_WORDS).join(" "), () => "");
    openings.set(eventId, got);
  }
  return got;
}

/**
 * final-4 N4: a compact live preview of the job's cover letter, for the Jobs first screen. A saved letter's opening
 * plays word by word at the writer's reading pace, a knob at its end. With none, the letter's frame (subject and
 * greeting) waits with the knob, since writing a draft for every job looked at would spend a model call each. A click
 * (or Enter) opens the full writer through `onOpen`.
 */
export function CoverPreview({ eventId, job, onOpen }: { eventId: string; job?: JobEvent; onOpen: () => void }) {
  const { api } = useJobs();
  const [opening, setOpening] = useState<string | null>(null);
  const text = useRef<HTMLSpanElement>(null);
  useEffect(() => {
    let live = true;
    setOpening(null);
    void openingOf(api, eventId).then((o) => { if (live) setOpening(o); });
    return () => { live = false; };
  }, [api, eventId]);
  useEffect(() => {
    const el = text.current;
    if (!el || !opening) return;
    const words = opening.split(" ");
    if (matchMedia?.("(prefers-reduced-motion: reduce)").matches) { el.textContent = opening; return; }
    let shown = 0, frame = 0, last = 0, carry = 0;
    const step = (t: number) => {
      carry += last ? Math.min(100, t - last) * AUTOPLAY_WPS / 1000 : 0;
      last = t;
      if (carry >= 1) {
        shown = Math.min(words.length, shown + Math.floor(carry));
        carry %= 1;
        el.textContent = words.slice(0, shown).join(" ");
      }
      if (shown < words.length) frame = requestAnimationFrame(step);
    };
    el.textContent = "";
    frame = requestAnimationFrame(step);
    return () => cancelAnimationFrame(frame);
  }, [opening]);
  const frame = job ? draftFrame(job) : null;
  return (
    <button type="button" className="cover-preview" onClick={onOpen} aria-label="Open the cover note" data-saved={opening ? "" : undefined}>
      <span className="t-label">Cover note</span>
      {opening ? (
        <span className="cover-preview-text"><span ref={text} /><i className="cover-preview-knob" aria-hidden="true" /></span>
      ) : (
        <span className="cover-preview-text cover-preview-frame">
          {frame?.header.at(-1)}{"\n"}{frame?.salutation ?? "Dear Hiring Manager,"}{"\n"}<i className="cover-preview-knob" aria-hidden="true" />
        </span>
      )}
    </button>
  );
}
