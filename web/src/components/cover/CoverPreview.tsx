import { useEffect, useRef, useState } from "react";
import { AUTOPLAY_WPS } from "../../lib/spaceship/writer";
import { draftFrame } from "../../lib/cover";
import type { JobEvent } from "../../lib/jobtypes";
import type { JobsApi } from "../../lib/jobsapi";
import { useJobs } from "../jobs/JobRadar";

/** Words a preview plays: more than the box shows at its tallest (Why's free height), so it fills and fades. */
const PREVIEW_WORDS = 120;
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

/** The letter's frame as text (date, recipient, subject, greeting): what a job with no saved letter types out. */
export function frameText(job: JobEvent, today = new Date()): string {
  const f = draftFrame(job, today);
  const lines = f.header.filter((l) => l !== "\u00a0");
  while (lines[0] === "") lines.shift();
  return [...lines, "", f.salutation].join("\n").replace(/\n{3,}/g, "\n\n");
}

/**
 * final-4 N4, final-5 R2: a live preview of the job's cover letter, for the Jobs first screen. A saved letter's
 * opening types itself word by word at the writer's reading pace, a knob at its end. With none, the letter's frame
 * (date, recipient, subject, greeting) types itself the same way: writing on the first screen without a model call,
 * since drafting for every job looked at would spend one each. A click (or Enter) opens the writer through `onOpen`.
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
  // What plays once the saved letter is read: its opening, or the frame when there is none.
  const play = opening || (opening === "" && job ? frameText(job) : null);
  useEffect(() => {
    const el = text.current;
    if (!el || !play) return;
    // Words with the spaces and line breaks after them, so the frame's lines keep their breaks as they type.
    const words = play.match(/\S+\s*/g) ?? [];
    if (matchMedia?.("(prefers-reduced-motion: reduce)").matches) { el.textContent = play; return; }
    let shown = 0, frame = 0, last = 0, carry = 0;
    const step = (t: number) => {
      carry += last ? Math.min(100, t - last) * AUTOPLAY_WPS / 1000 : 0;
      last = t;
      if (carry >= 1) {
        shown = Math.min(words.length, shown + Math.floor(carry));
        carry %= 1;
        el.textContent = words.slice(0, shown).join("");
      }
      if (shown < words.length) frame = requestAnimationFrame(step);
    };
    el.textContent = "";
    frame = requestAnimationFrame(step);
    return () => cancelAnimationFrame(frame);
  }, [play]);
  return (
    <button type="button" className="cover-preview" onClick={onOpen} aria-label="Open the cover note" data-saved={opening ? "" : undefined}>
      <span className="t-label">Cover note</span>
      <span className={`cover-preview-text${opening ? "" : " cover-preview-frame"}`}><span ref={text} /><i className="cover-preview-knob" aria-hidden="true" /></span>
    </button>
  );
}
