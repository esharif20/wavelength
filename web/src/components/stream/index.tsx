// Spaceship's feel in Wavelength's own look (JR-23): streamed words land with a brief accent that fades to
// ink, changed words between two versions are the only ones that move, and a one-line status strip shows
// real readings, each flashing when it changes. Sound comes from lib/sound (ported from Spaceship, MIT).
// Importable by any view: StreamText, DiffText, StatusStrip, SoundToggle.
import { Fragment, useEffect, useLayoutEffect, useRef, useState, type ReactNode } from "react";
import { isSoundOn, onSoundChange, setSoundOn, startSound } from "../../lib/sound/engine";
import { sounds, xOf } from "../../lib/sound/sounds";
import { useReducedMotionPref } from "../../lib/theme";

/** How long a landed word keeps its accent (matches --d-reveal in the stylesheet). */
const LAND_MS = 650;
const pieces = (text: string) => text.split(/(\s+)/).filter((p) => p !== "");

/**
 * Streamed text. Words that arrive after the first render land: an accent fading to ink, and a soft tick
 * each when sound is on. Text already there on mount (a cached briefing) does not land or tick.
 */
export function StreamText({ text, className, silent, landOnMount }: { text: string; className?: string; silent?: boolean; /** A piece that first appears mid-stream (a new sentence) lands from its first word. */ landOnMount?: boolean }) {
  const reduce = useReducedMotionPref();
  const ref = useRef<HTMLSpanElement>(null);
  const parts = pieces(text);
  const words = parts.filter((p) => p.trim()).length;
  const seen = useRef<number | null>(null);
  // When each word index landed (performance.now()); words keep their class until the accent has faded, so
  // the next token's render does not cut the animation short.
  const landed = useRef<number[]>([]);
  const now = performance.now();
  if (seen.current === null) seen.current = landOnMount ? 0 : words;
  for (let i = landed.current.length; i < words; i++) landed.current[i] = i < seen.current ? -Infinity : now;
  if (words < landed.current.length) landed.current.length = words;

  useEffect(() => {
    const grew = words - (seen.current ?? words);
    seen.current = words;
    if (grew > 0 && !silent) sounds.words(grew, xOf(ref.current));
  }, [words, silent]);

  let w = -1;
  return (
    <span ref={ref} className={`stream ${className ?? ""}`}>
      {parts.map((p, i) => {
        if (!p.trim()) return <Fragment key={i}>{p}</Fragment>;
        w++;
        const fresh = !reduce && now - landed.current[w] < LAND_MS;
        return <span key={i} className={fresh ? "land" : undefined}>{p}</span>;
      })}
    </span>
  );
}

/** Word-level diff: which words of `next` are not in `prev`, by longest common subsequence. */
export function changedWords(prev: string, next: string): boolean[] {
  const a = prev.split(/\s+/).filter(Boolean), b = next.split(/\s+/).filter(Boolean);
  const dp = Array.from({ length: a.length + 1 }, () => new Array<number>(b.length + 1).fill(0));
  for (let i = a.length - 1; i >= 0; i--) for (let j = b.length - 1; j >= 0; j--) dp[i][j] = a[i] === b[j] ? dp[i + 1][j + 1] + 1 : Math.max(dp[i + 1][j], dp[i][j + 1]);
  const out = new Array<boolean>(b.length).fill(true);
  for (let i = 0, j = 0; i < a.length && j < b.length;) {
    if (a[i] === b[j]) { out[j] = false; i++; j++; } else if (dp[i + 1][j] >= dp[i][j + 1]) i++; else j++;
  }
  return out;
}

/**
 * One version of a text against the one before it: only the words that changed land. `mark(word)` may wrap
 * a word (the tailor's "not in your bullet" highlight); it is applied to every word.
 */
export function DiffText({ text, prev, mark, className }: { text: string; prev?: string; mark?(word: string, i: number): ReactNode; className?: string }) {
  const reduce = useReducedMotionPref();
  const changed = prev === undefined || prev === text ? null : changedWords(prev, text);
  let w = -1;
  return (
    // Keyed by the text so a new version remounts and its changed words animate from the start.
    <span key={text} className={`stream ${className ?? ""}`}>
      {pieces(text).map((p, i) => {
        if (!p.trim()) return <Fragment key={i}>{p}</Fragment>;
        w++;
        const body = mark ? mark(p, w) : p;
        // Reduced motion keeps a still mark, so a swap still says which words changed.
        return <span key={i} className={changed?.[w] ? (reduce ? "landed" : "land") : undefined}>{body}</span>;
      })}
    </span>
  );
}

export interface Reading {
  name: string;
  /** Short label; `title` spells it out on hover and to screen readers. */
  label: string;
  title: string;
  /** Undefined reads as a dash: not measured yet. */
  value?: string | number;
  suffix?: string;
}

/** A strip of real readings (Spaceship's status line). A reading that changes flashes, then settles. */
export function StatusStrip({ readings, live, label }: { readings: Reading[]; live?: boolean; label: string }) {
  const prev = useRef<Record<string, string>>({});
  const reduce = useReducedMotionPref();
  const [, tick] = useState(0);
  const changed = new Set<string>();
  for (const r of readings) {
    const v = r.value === undefined ? "" : String(r.value);
    if (prev.current[r.name] !== undefined && prev.current[r.name] !== v) changed.add(r.name);
  }
  useLayoutEffect(() => {
    prev.current = Object.fromEntries(readings.map((r) => [r.name, r.value === undefined ? "" : String(r.value)]));
  });
  useEffect(() => { if (changed.size) { const t = window.setTimeout(() => tick((n) => n + 1), LAND_MS); return () => window.clearTimeout(t); } });
  return (
    <p className="statusstrip t-data m-0" data-live={live || undefined} aria-label={label}>
      {readings.map((r) => (
        <span key={`${r.name}-${changed.has(r.name) ? String(r.value) : "rest"}`} className="reading" data-field={r.name}>
          <abbr title={r.title}>{r.label}</abbr>
          <b className={!reduce && changed.has(r.name) ? "land" : undefined}>{r.value === undefined ? "–" : r.value}{r.value !== undefined && r.suffix ? <small>{r.suffix}</small> : null}</b>
          <span className="sr-only">{r.title}</span>
        </span>
      ))}
    </p>
  );
}

/** The remembered sound switch. Sound is on by default; browsers start audio on the first gesture. */
export function useSound(): [boolean, (on: boolean) => void] {
  const [on, setOn] = useState(isSoundOn);
  useEffect(() => { startSound(); return onSoundChange(setOn); }, []);
  return [on, setSoundOn];
}

const HINT_KEY = "wl-sound-hint";
export function SoundToggle({ className }: { className?: string }) {
  const [on, set] = useSound();
  // One-time hint: browsers keep audio silent until a click, so say so and let the owner hear a chime now.
  const [hint, setHint] = useState(() => { try { return localStorage.getItem(HINT_KEY) !== "1"; } catch { return false; } });
  const heardIt = () => { try { localStorage.setItem(HINT_KEY, "1"); } catch { /* shown again next visit */ } setHint(false); };
  return (
    <>
      {on && hint && (
        <button type="button" className="btn ghost t-meta hide-phone whitespace-nowrap" onClick={() => { sounds.ladderReady(innerWidth - 40); heardIt(); }}>
          Sound on, click to hear
        </button>
      )}
      <button type="button" className={`btn ghost icon ${className ?? ""}`} aria-pressed={on} aria-label="Sound" title={on ? "Sound on" : "Sound off"} onClick={() => { set(!on); heardIt(); }}>
        <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.75" strokeLinecap="square" aria-hidden="true">
          <path d="M4 9h4l5-4v14l-5-4H4z" />
          {on ? <path d="M16 9a4 4 0 0 1 0 6M18.5 6.5a7.5 7.5 0 0 1 0 11" /> : <path d="M16 9l5 6M21 9l-5 6" />}
        </svg>
      </button>
    </>
  );
}
