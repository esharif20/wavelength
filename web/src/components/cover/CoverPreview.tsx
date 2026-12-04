import { useEffect, useRef, useState } from "react";
import { AUTOPLAY_WPS } from "../../lib/spaceship/writer";
import { draftFrame } from "../../lib/cover";
import type { JobEvent } from "../../lib/jobtypes";
import type { JobsApi } from "../../lib/jobsapi";
import { useJobs } from "../jobs/JobRadar";

/** Words a preview plays: more than the box shows at its tallest (Why's free height at 2560), so it fills and fades. */
const PREVIEW_WORDS = 220;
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

/** The frame's last lines, from the subject on: what a small preview has room for (final-6 F2: at 1024 the stage's
 * copy showed the date and the recipient and was cut before the subject). */
export function frameTail(frame: string): string {
  const lines = frame.split("\n");
  const at = lines.findIndex((l) => /^subject\b/i.test(l.trim()));
  return at < 0 ? frame : lines.slice(at).filter((l) => l.trim()).join("\n");
}

/** Mono glyphs are about 0.6 em wide; the line is 1.6 em. */
const GLYPH = 0.6, LEADING = 1.6;
/**
 * final-6 F2: the largest type, 14 to 18 px, at which the whole text fits a box `w` by `h` px. Counted, not measured:
 * each hard line wraps at w / (0.6 em) characters, so sizing the type reads no layout and does not change as it types.
 */
export function fitType(text: string, w: number, h: number, min = 14, max = 18): number {
  const lines = text.split("\n");
  for (let f = max; f > min; f -= 0.5) {
    const perLine = Math.max(1, Math.floor(w / (GLYPH * f)));
    const n = lines.reduce((sum, l) => sum + Math.max(1, Math.ceil(l.length / perLine)), 0);
    if (n * LEADING * f <= h) return f;
  }
  return min;
}

/**
 * final-4 N4, final-5 R2: a live preview of the job's cover letter, for the Jobs first screen. A saved letter's
 * opening types itself word by word at the writer's reading pace, a knob at its end. With none, the letter's frame
 * (date, recipient, subject, greeting) types itself the same way: writing on the first screen without a model call,
 * since drafting for every job looked at would spend one each. A click (or Enter) opens the writer through `onOpen`.
 */
export function CoverPreview({ eventId, job, onOpen, compact }: {
  eventId: string; job?: JobEvent; onOpen: () => void;
  /** A small box (the stage's corner at 1024): the frame types from its subject line. */
  compact?: boolean;
}) {
  const { api } = useJobs();
  const [opening, setOpening] = useState<string | null>(null);
  const text = useRef<HTMLSpanElement>(null);
  const button = useRef<HTMLButtonElement>(null);
  // The free box the preview may take (its slot), from a ResizeObserver: no layout read on the main path.
  const [room, setRoom] = useState<{ w: number; h: number } | null>(null);
  useEffect(() => {
    const slot = button.current?.parentElement;
    if (compact || !slot || typeof ResizeObserver === "undefined") return;
    const ro = new ResizeObserver(([e]) => setRoom({ w: e.contentRect.width, h: e.contentRect.height }));
    ro.observe(slot);
    return () => ro.disconnect();
  }, [compact]);
  useEffect(() => {
    let live = true;
    setOpening(null);
    void openingOf(api, eventId).then((o) => { if (live) setOpening(o); });
    return () => { live = false; };
  }, [api, eventId]);
  // What plays once the saved letter is read: its opening, or the frame when there is none.
  const play = opening || (opening === "" && job ? (compact ? frameTail(frameText(job)) : frameText(job)) : null);
  // The box's chrome: 12 px padding either side, 20 px top and bottom, the label and its gap (24 px), the knob's line.
  const fit = room && play ? fitType(play, room.w - 24, room.h - 20 - 24 - 22) : null;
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
    <button ref={button} type="button" className="cover-preview" onClick={onOpen} aria-label="Open the cover note" data-saved={opening ? "" : undefined}
      data-over={fit === 14 ? "" : undefined} style={fit ? { ["--fit" as string]: `${fit}px` } : undefined}>
      <span className="t-eyebrow">Cover note</span>
      <span className={`cover-preview-text${opening ? "" : " cover-preview-frame"}`}><span ref={text} /><i className="cover-preview-knob" aria-hidden="true" /></span>
    </button>
  );
}
