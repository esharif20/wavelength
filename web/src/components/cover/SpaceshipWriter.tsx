import { Help } from "../bits/Help";
import { TRIMMED_EVENT } from "../../lib/coverstream";
import { ApiRequestError } from "../../lib/api";
import { type ReactNode, useCallback, useEffect, useId, useLayoutEffect, useRef, useState } from "react";
import { canLeanAway, claimReason, isUnchecked, nextStop, sentences, snapDials, toTex, toTxt, type Cap, type CoverAxes as CoverAxesData, type CoverEvent, type CoverSource, type Dials, type Variant, COVER_VIEW_KEY, letterLength, readCoverView } from "../../lib/cover";
import { CompanyBrief } from "./CompanyBrief";
import type { CompanyFact, CoverLetterFrame } from "../../lib/jobtypes";
import type { Control, Dimension } from "../../lib/spaceship/dimension";
import { createWriter, type Paragraph } from "../../lib/spaceship/writer";
import { steerWire, type WireSteering } from "../../lib/spaceship/steerwire";
import type { ParitySources } from "../../lib/spaceship/parity";
import { GhostPanel, MarginHandles, keepPointer, type Ghost } from "./MarginHandles";
import { CoverAxes } from "./CoverAxes";
import { createSplice } from "../../lib/spaceship/splice";
import { sounds as cues } from "../../lib/spaceship/sounds";
import { restAt, spokeKey, withSpoke, type Rest, type Spoke } from "../../lib/coverspokes";
import { SentenceMenu } from "./SentenceMenu";
import { GapQuestion } from "./GapQuestion";
import { RequirementMap } from "./RequirementMap";
import { GhostDemo } from "./GhostDemo";
import { CoverTour, seenTour } from "./CoverTour";
import { FastDraftActions, FastDraftPill } from "./FastDraftActions";
import { addWithin, BOX_MAX_WORDS, boxesIn, snapToWords, nextSize, decayed, loadEmphases, saveEmphases, setLiveEmphases, weightOf, type Emphasis, type EmphasisSource, type ThemeWire } from "../../lib/coveremphasis";
import { EmphasisPanel } from "./EmphasisPanel";
import { forget, remember } from "../../lib/covermemory";
import { axesReader } from "../../lib/coveraxes";
import type { Span } from "../../lib/spaceship/segments";
import { startSound } from "../../lib/sound/engine";

/** The writer's future knobs: the tone the cover prompt takes, as Spaceship's two-pole scales. */
export const DIMENSIONS: Dimension[] = [
  { name: "warmth", kind: "scale", low: "formal", high: "warm" },
  { name: "technical", kind: "scale", low: "plain", high: "detailed" },
  { name: "length", kind: "scale", low: "short", high: "long" },
];

/** The dials a pass is written with: each knob pulls its dial from the base toward its position, as far as its strength. */
export function dialsOf(base: Dials, controls: Control[]): Dials {
  const out = { ...base };
  for (const { dimension, position, strength } of controls) {
    const k = dimension.name as keyof Dials;
    if (k in out) out[k] = Math.min(1, Math.max(0, base[k] + (position - base[k]) * strength));
  }
  return out;
}

/** Cover feel B: a stored letter is written on from the knob the first time it is opened in a day; opened again that
 *  day it shows at once, the knob at its end. Kept per letter (its job and its words) on this device. */
const seenKey = (filename: string) => `wl.cover.seen.${filename}`;
const today = (now: Date) => now.toISOString().slice(0, 10);
function textSum(text: string) {
  let h = 5381;
  for (let i = 0; i < text.length; i++) h = ((h * 33) ^ text.charCodeAt(i)) >>> 0;
  return h.toString(36);
}
export function seenToday(filename: string, text: string, now = new Date()) {
  try {
    const got = JSON.parse(localStorage.getItem(seenKey(filename)) ?? "null") as { day?: string; sum?: string } | null;
    return got?.day === today(now) && got.sum === textSum(text);
  } catch { return false; }
}
export function markSeen(filename: string, text: string, now = new Date()) {
  try { localStorage.setItem(seenKey(filename), JSON.stringify({ day: today(now), sum: textSum(text) })); } catch { /* private mode: this visit only */ }
}

/** Cover v7 select to steer. */
export interface SelectEdit { before: string; para: string; after: string; themes: { span: string; source: "letter" | "ad" | "research" }[]; locked: string[] }
type SelState = { state: "streaming" | "done" | "refused" | "gap"; span?: string; reason?: string; requirement?: string; firstMs?: number; micro?: number };
/** A selection steers once it has been still this long (brief cover-v7: settle ~250 ms). */
export const SELECT_SETTLE_MS = 250;
const clip = (s: string) => (s.length > 48 ? `${s.slice(0, 47)}…` : s);
function refusedLine(r: string | undefined) {
  if (r === "cap") return PAUSED;
  if (r === "locked") return "That sentence is locked";
  if (r === "no change") return "No change this time: try selecting other words";
  return "No rewrite this time: try another selection";
}
/** While a rewrite streams: what is left of the old sentence past as many words as the new text has so far. */
export function reformTail(old: string, got: string) {
  const n = (got.match(/\S+/g) ?? []).length;
  const rest = (old.trim().match(/\S+/g) ?? []).slice(n).join(" ");
  const tail = old.match(/\s*$/)![0];
  return (rest ? (/\s$/.test(got) || !got ? "" : " ") + rest : "") + tail;
}
/** [start, end) of `sentence` in `text`, whitespace taken loosely (the writer wraps lines); null if absent. */
function spanOfLoose(text: string, sentence: string): [number, number] | null {
  const words = sentence.trim().split(/\s+/).filter(Boolean);
  if (!words.length) return null;
  const m = new RegExp(words.map((w) => w.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")).join("\\s+")).exec(text);
  return m ? [m.index, m.index + m[0].length] : null;
}
/** [start, end) of `range` in `el`'s single text node, or null when it lies outside it. */
function offsetsIn(el: HTMLElement, range: Range): [number, number] | null {
  const node = el.firstChild;
  if (!node || range.startContainer !== node || range.endContainer !== node) return null;
  return range.startOffset < range.endOffset ? [range.startOffset, range.endOffset] : null;
}

export function sentenceSpans(text: string): Span[] {
  let start = 0;
  return sentences(text).map((s) => { const span = { start, end: start + s.trimEnd().length }; start += s.length; return span; });
}

/** `fresh`: a Regenerate. The first draft of a letter with nothing saved asks without it (the api then serves a stored one). */
type Write = (dials: Dials, prefix: string, signal: AbortSignal, fresh?: boolean, fast?: boolean, steer?: WireSteering) => AsyncIterable<CoverEvent>;

/** A rewrite is claim-checked once the letter has settled this long (cover v3: never per pass). */
const SETTLE_CHECK_MS = 3000;
/** W3: passes kept as versions. */
const VERSIONS = 5;
/** Cover v6 fan status lines (owner 03:50: a hold never does nothing). */
const FINDING = "Finding spokes…";
const NOTHING_NEW = "Nothing new to bring in here: add a gap answer";
const NO_REST = "Move the knob into a paragraph to steer it";
/** No verdict (a spent cap, a busy counter): neither a flag nor a green mark; counted as not checked yet. */
const unchecked = isUnchecked;
/** A flag's reason: the claim words the check could not find (cover v4: never "not checked" as a reason). */
const reasonOf = (unsupported: string[]) => claimReason(unsupported) ?? "Not in your CV or the ad.";

/**
 * Cover v2 (owner ask): Spaceship's writer, ported (lib/spaceship). A knob you drag through the letter shows it word
 * by word; press past the knob to pull it; drag back and rest to have everything past it written again; double click
 * and hold the knob for a fan of future knobs (warmth, technical, length) that steer what comes next. React renders
 * the frame once; the port draws everything that moves.
 */
/** The letter's paragraphs as the tailor counts them (split on blank lines, empty ones skipped), with their spans. */
const spansOf = (full: string) => [...full.matchAll(/[^\n]+(?:\n(?!\n)[^\n]*)*/g)]
  .filter((m) => m[0].trim()).map((m) => ({ start: m.index, end: m.index + m[0].length, text: m[0].trim() }));

export function SpaceshipWriter({ write, check, variants, prewrite, keep, axes, lean, aim, alts, spokes, select, gist, meter, onBase, menu, draftFrame, base, initial, initialChecks, initialLetter, lastDraft, onWriteSelf, parity, writeOn, filename = "cover-note" }: {
  write: Write; base: Dials;
  /** Spaceship parity's look-ahead, links, relevance and realisation (default: simulated, as in sample mode). */
  parity?: ParitySources;
  /** One claim check of the whole letter (only unchecked sentences cost a call), run once a rewrite has settled. */
  check?: (text: string) => Promise<{ checks: { supported: boolean; unsupported: string[] }[] }>;
  /** The scrubber's endings for the sentence at the knob (CoverNote asks the api). */
  variants?: (dials: Dials, before: string, ending: string, signal: AbortSignal) => Promise<{ variants: Variant[]; reason?: string }>;
  /** Cover budget: write a stop ahead into the tailor's cache (no text back); resolves whether it was written. */
  prewrite?: (dials: Dials, kept: string, signal: AbortSignal) => Promise<{ prewritten: boolean; reason?: string; text?: string }>;
  /** Stores the letter as it stands, with no model call (restore): a lean put in, or undone. */
  keep?: (text: string) => Promise<void>;
  /** Cover v3 C2+C3: the job's axes and the letter's place on each (the embedder; no model call). */
  axes?: (text: string) => Promise<CoverAxesData>;
  /** One paragraph leaned toward (pull > 0) or away from an axis, on the fast model; a refusal has a reason. */
  lean?: (dials: Dials, before: string, para: string, after: string, axis: number, pull: number, signal: AbortSignal) => Promise<{ text?: string; refused?: string }>;
  /** The bar #2, Aim: one span rewritten with the evidence the owner chose ("bullet:<id>" or "fact:<n>"). */
  aim?: (dials: Dials, before: string, span: string, after: string, evidence: string, signal: AbortSignal) => Promise<{ text?: string; refused?: string; checks?: { supported: boolean; unsupported: string[] }[] }>;
  /** The bar #5: up to three versions of one paragraph (one call, only when the owner asks). */
  alts?: (dials: Dials, before: string, para: string, after: string, signal: AbortSignal) => Promise<{ alts: string[]; refused?: string }>;
  /** Cover v6: the fan's spokes for the rest of the paragraph after the knob (one call per rest). */
  spokes?: (dials: Dials, before: string, rest: string, after: string, signal: AbortSignal) => Promise<{ spokes: Spoke[]; best?: string; refused?: string }>;
  /** Cover v7: select to steer. The sentences at a selection (or, for an ad phrase, the nearest ones) re-written, streamed. */
  select?: (dials: Dials, edit: SelectEdit, signal: AbortSignal) => AsyncIterable<CoverEvent>;
  /** F emphasis: a highlighted span's gist and meter anchors (one short call), and the meters of a letter (embedder). */
  gist?: (span: string, letter: string) => Promise<{ gist: string; low?: number; high?: number } | { refused: string }>;
  meter?: (letter: string, themes: ThemeWire[]) => Promise<number[][]>;
  /** Style: the tone and length dials changed (the base the writer writes from). */
  onBase?: (d: Dials) => void;
  /** The frame as it will be (lib/cover draftFrame), shown until the stream's own arrives: the body never jumps. */
  draftFrame?: Pick<CoverLetterFrame, "header" | "salutation" | "sign_off">;
  /** One quiet secondary menu in the head (final-3 F5: the own-model tools), opened over the letter. */
  menu?: { label: string; body: ReactNode };
  /** The saved letter's header, greeting, sign-off and length checks. */
  initialLetter?: CoverLetterFrame | null;
  /** The saved letter's claim check, sentence by sentence. */
  initialChecks?: { supported: boolean; unsupported: string[] }[];
  /** The stored letter, for the limit card when the page is empty (a Regenerate was refused). */
  lastDraft?: string;
  /** "Write it myself" on the limit card: the menu's paste box opens (CoverNote). */
  onWriteSelf?: () => void;
  /** A saved letter: written on from the knob at stream pace (shown at once if seen today); no call until the owner steers. */
  initial?: string; filename?: string;
  /** Cover feel B: `initial` is written on from the knob at stream pace unless it was seen today (CoverNote sets it). */
  writeOn?: boolean;
}) {
  // Cover v4: the job's axes, read through one throttled, retried and cached reader per job (filename names the job).
  const readAxes = useRef(axes ? axesReader(filename, (t) => axes(t)) : null).current;
  const [reveal] = useState(() => !!writeOn && !!initial?.trim() && !seenToday(filename, initial));
  const root = useRef<HTMLDivElement>(null);
  // The bar #1, Lock: sentences (by their words) no rewrite may touch, kept per job across visits.
  const lockKey = `wl.cover.locks.${filename}`;
  const locks = useRef<Set<string>>(new Set(readLocks(lockKey)));
  const [lockCount, setLockCount] = useState(locks.current.size);
  /** The sentence the owner picked (a click on it, or L on the knob): what Lock and Aim act on. */
  const [picked, setPicked] = useState<number | null>(null);
  // QA final P0: Lock, Swap evidence and Versions lived only in the side panel after a click, and a first-time reader
  // never found them. Hovering or picking a sentence now shows them beside it, with their keys.
  const [hovered, setHovered] = useState<number | null>(null);
  const hoverOff = useRef(0);
  const leaveSoon = () => { window.clearTimeout(hoverOff.current); hoverOff.current = window.setTimeout(() => setHovered(null), 350); };
  const [toolHint, setToolHint] = useState(() => { try { return localStorage.getItem(HINT_KEY) !== "seen"; } catch { return true; } });
  const doneHint = () => { setToolHint(false); try { localStorage.setItem(HINT_KEY, "seen"); } catch { /* private mode: this visit only */ } };
  /** Bumped by the toolbar's Swap: the panel brings its evidence list into view and focuses it. */
  const [swapAsk, setSwapAsk] = useState(0);
  const lockedSpans = (full: string) => {
    const list = sentences(full), spans = sentenceSpans(full);
    return spans.filter((_, i) => locks.current.has(list[i].trim()));
  };
  const toggleLock = (i: number) => {
    const s = sentences(writer.current?.text() ?? "")[i]?.trim();
    if (!s) return;
    const on = !locks.current.has(s);
    if (on) locks.current.add(s); else locks.current.delete(s);
    try { localStorage.setItem(lockKey, JSON.stringify([...locks.current])); } catch { /* private mode: this visit only */ }
    setLockCount(locks.current.size);
    (on ? cues.lock : cues.unlock)(xOfEl(root.current));
    writer.current?.mark();
  };
  // The bar #2, Aim: the words selected inside the picked sentence (the span), the swap in flight, and the last one
  // (its before and after, shown in place in the panel, with Undo).
  const [selText, setSelText] = useState("");
  // Live 2026-12-04: a keep that the api refused (a letter over its size cap) was dropped without a word, and the
  // owner's change was lost on reopen. A failed keep now says so; the letter on screen is untouched.
  const [unsaved, setUnsaved] = useState<string | null>(null);
  const saveLetter = (text: string) => {
    if (!keep) return;
    keep(text).then(() => setUnsaved(null), (e: unknown) => setUnsaved(e instanceof Error && e.message ? e.message : "the save failed"));
  };
  // F emphasis: the owner's highlighted spans for this letter (kept on the device, by filename), and their meters.
  const [emph, setEmph] = useState<Emphasis[]>(() => loadEmphases(filename));
  const [emphMeters, setEmphMeters] = useState<number[][] | null>(null);
  const [emphBusy, setEmphBusy] = useState<string | null>(null);
  const emphNow = useRef(emph);
  emphNow.current = emph;
  useEffect(() => { saveEmphases(filename, emph); setLiveEmphases(filename, emph, emphMeters); }, [emph, emphMeters, filename]);
  useEffect(() => () => setLiveEmphases(filename, [], null), [filename]);
  // Cover v6: the word boxes are drawn by the writer with its claim boxes; redraw when they change.
  useEffect(() => { writer.current?.mark(); }, [emph]);
  /** Cover v6: a click on a word box steps it small, medium, big, then off. True when the click was on a box. */
  const stepBox = (el: HTMLElement, x: number, y: number) => {
    const at = offsetAt(el, x, y);
    const hit = at >= 0 && boxesIn(el.textContent ?? "", emphNow.current).find((b) => at >= b.start && at <= b.end);
    if (!hit) return false;
    const e = emphNow.current.find((x2) => x2.id === hit.id)!;
    const n = nextSize(e.strength);
    if (n === null) {
      const k = emphNow.current.indexOf(e);
      setEmph((l) => l.filter((x2) => x2.id !== e.id));
      setEmphMeters((m) => (m && k >= 0 ? m.filter((_, j) => j !== k) : m));
      cues.reject(xOfEl(root.current));
    } else {
      setEmph((l) => l.map((x2) => (x2.id === e.id ? { ...x2, strength: n, revs: 0 } : x2)));
      cues.variantFlip(n, xOfEl(root.current));
    }
    return true;
  };
  const askMeter = (list = emphNow.current) => {
    const text = writer.current?.text() ?? "";
    // Every emphasis, faded or on target too, so the meters line up with the list.
    const wire = list.map((e) => ({ span: e.span, gist: e.gist, source: e.source, weight: weightOf(e), ...(e.low !== undefined && e.high !== undefined ? { low: e.low, high: e.high } : {}) }));
    if (!meter || !text.trim() || !list.some((e) => e.low !== undefined)) return;
    meter(text, wire).then(setEmphMeters, () => {});
  };
  /** Highlight to emphasise: the span (or the picked sentence), its source, one gist call; then it steers. */
  const emphasise = async (span: string, source: EmphasisSource, strength = 2) => {
    const s = span.trim().slice(0, 300);
    if (!gist || !s || emphBusy) return;
    setEmphBusy(s);
    try {
      const got = await gist(s, writer.current?.text() ?? "");
      if ("refused" in got) { setError(got.refused === "cap" ? PAUSED : `No emphasis this time: ${got.refused}.`); cues.reject(xOfEl(root.current)); return; }
      const e: Emphasis = { id: `${Date.now().toString(36)}${Math.random().toString(36).slice(2, 6)}`, span: s, gist: got.gist, source, strength, pinned: false, revs: 0,
        ...(got.low !== undefined && got.high !== undefined ? { low: got.low, high: got.high } : {}) };
      const next = addWithin(emphNow.current, e);
      setEmph(next);
      cues.accept(xOfEl(root.current));
      askMeter(next);
    } catch { cues.reject(xOfEl(root.current)); }
    finally { setEmphBusy(null); }
  };
  const [aiming, setAiming] = useState<string | null>(null);
  const [aimed, setAimed] = useState<{ at: number; old: string; next: string; refused?: string; evidence?: string } | null>(null);
  const aimCtl = useRef<AbortController | null>(null);
  const runAim = async (i: number, evidence: string) => {
    const w = writer.current;
    if (!w || !aim) return;
    const full = w.text(), sp = sentenceSpans(full)[i];
    if (!sp) return;
    const sentence = full.slice(sp.start, sp.end);
    if (locks.current.has(sentence.trim())) { setAimed({ at: sp.start, old: sentence, next: sentence, refused: "this sentence is locked" }); cues.reject(xOfEl(root.current)); return; }
    const want = selText.trim();
    const k = want && want !== sentence.trim() ? sentence.indexOf(want) : -1;
    const a = k >= 0 ? sp.start + k : sp.start, b = k >= 0 ? a + want.length : sp.end;
    await aimRange(a, b, evidence, i);
  };
  /** Rewrites letter[a, b) with `evidence`; `i` is the sentence whose check the answer carries (-1: a paragraph). */
  const aimRange = async (a: number, b: number, evidence: string, i: number) => {
    const w = writer.current;
    if (!w || !aim) return;
    const full = w.text();
    aimCtl.current?.abort();
    const ac = new AbortController();
    aimCtl.current = ac;
    setAiming(evidence);
    try {
      let got = await aim(dialsOf(baseRef.current, []), full.slice(0, a), full.slice(a, b), full.slice(b), evidence, ac.signal);
      if (ac.signal.aborted) return;
      if (got.text && echoesPrompt(got.text, full.slice(b))) got = { refused: "the rewrite repeated the prompt" };
      if (!got.text || w.text() !== full) {
        setAimed({ at: a, old: full.slice(a, b), next: full.slice(a, b), refused: got.refused === "cap" ? PAUSED : got.refused ?? "no rewrite came back" });
        cues.reject(xOfEl(root.current));
        if (got.refused === "cap") setFastSpent(true);
        return;
      }
      // Only the span changes: every other byte of the letter is the one it was (and a locked sentence inside a
      // paragraph-wide swap is put back word for word).
      const put = i < 0 ? keepLocked(full.slice(a, b), got.text, locks.current) : got.text;
      const next = w.replaceParagraph(a, b, put);
      saveLetter(next);
      remember(evidence);
      setAimed({ at: a, old: full.slice(a, b), next: put, evidence });
      setSelText("");
      // The swap's own cue first: within the 60 ms spacing a claim cue after it is not heard (one sound per action).
      cues.evidenceSwap(xOfEl(root.current));
      const c = i >= 0 ? got.checks?.[0] : undefined;
      if (i < 0) settleRef.current(); // a paragraph swap is checked once the letter settles
      if (c && !unchecked(c)) {
        if (c.supported) { claims.current.delete(i); backed.current.add(i); cues.claimCleared(xOfEl(root.current)); }
        else { claims.current.set(i, reasonOf(c.unsupported)); backed.current.delete(i); cues.claimFlagged(xOfEl(root.current)); }
        setFlagged([...claims.current.entries()].sort((x, y) => x[0] - y[0]));
      }
      w.mark();
      measureMargin();
      measureAxes();
    } catch {
      if (!ac.signal.aborted) { setAimed({ at: a, old: full.slice(a, b), next: full.slice(a, b), refused: "the rewrite failed" }); cues.reject(xOfEl(root.current)); }
    } finally {
      if (aimCtl.current === ac) { aimCtl.current = null; setAiming(null); }
    }
  };
  // The bar #5: versions of the picked sentence's paragraph, shown in the letter itself; ← and → flip, Use keeps one,
  // Keep original (or Esc) puts the paragraph back. Nothing is kept until Use.
  // Owner 10:50 (lane draft): the tailor flags a paragraph that repeats the ad; a line under it offers one redraft.
  const [paraFlags, setParaFlags] = useState<{ para: number; message: string; busy?: boolean; refused?: string }[]>([]);
  const redraftFlag = async (para: number) => {
    const w = writer.current;
    if (!w || !alts) return;
    const full = w.text(), sp = spansOf(full)[para];
    if (!sp) return;
    setParaFlags((l) => l.map((f) => (f.para === para ? { ...f, busy: true, refused: undefined } : f)));
    try {
      const got = await alts(dialsOf(baseRef.current, []), full.slice(0, sp.start), sp.text, full.slice(sp.end), new AbortController().signal);
      const next = got.alts.find((t) => t.trim() && t.trim() !== sp.text);
      if (w.text() !== full || !next) {
        setParaFlags((l) => l.map((f) => (f.para === para ? { ...f, busy: false, refused: got.refused === "cap" ? PAUSED : "No redraft this time" } : f)));
        cues.reject(xOfEl(root.current));
        return;
      }
      saveLetter(w.replaceParagraph(sp.start, sp.end, next));
      setParaFlags((l) => l.filter((f) => f.para !== para));
      cues.rewriteLanded(xOfEl(root.current));
      w.mark(); settleRef.current(); measureAxes(); measureMargin();
    } catch {
      setParaFlags((l) => l.map((f) => (f.para === para ? { ...f, busy: false, refused: "The redraft failed" } : f)));
      cues.reject(xOfEl(root.current));
    }
  };
  const [alt, setAlt] = useState<{ start: number; original: string; list: string[]; k: number; busy?: boolean; refused?: string } | null>(null);
  const altNow = useRef(alt);
  altNow.current = alt;
  const askAlts = async (i: number) => {
    const w = writer.current;
    if (!w || !alts) return;
    const full = w.text();
    const sentStart = sentenceSpans(full)[i]?.start ?? -1;
    const sp = spansOf(full).find((p) => sentStart >= p.start && sentStart < p.end);
    if (!sp) return;
    if (sentences(sp.text).every((x) => locks.current.has(x.trim()))) { setAlt({ start: sp.start, original: sp.text, list: [], k: 0, refused: "every sentence in it is locked" }); return; }
    setAlt({ start: sp.start, original: sp.text, list: [], k: 0, busy: true });
    try {
      const got = await alts(dialsOf(baseRef.current, []), full.slice(0, sp.start), sp.text, full.slice(sp.end), new AbortController().signal);
      if (w.text() !== full) { setAlt(null); return; }
      const list = got.alts.filter((t) => !echoesPrompt(t, full.slice(sp.end))).map((t) => keepLocked(sp.text, t, locks.current)).filter((t) => t !== sp.text);
      if (!list.length) { setAlt({ start: sp.start, original: sp.text, list: [], k: 0, refused: got.refused === "cap" ? PAUSED : "no other versions this time" }); cues.reject(xOfEl(root.current)); return; }
      w.replaceParagraph(sp.start, sp.start + sp.text.length, list[0]);
      setAlt({ start: sp.start, original: sp.text, list, k: 0 });
      cues.variantFlip(1, xOfEl(root.current));
      w.mark();
    } catch { setAlt({ start: sp.start, original: sp.text, list: [], k: 0, refused: "the versions failed" }); cues.reject(xOfEl(root.current)); }
  };
  /** Shows version `k` (-1: the original) in place of the one shown now. */
  const flipAlt = (k: number) => {
    const w = writer.current, a = altNow.current;
    if (!w || !a || !a.list.length) return;
    const shown = a.k < 0 ? a.original : a.list[a.k];
    const n = a.list.length + 1;
    const next = ((((k + 1) % n) + n) % n) - 1; // cycles original, 1, 2, 3
    const text = next < 0 ? a.original : a.list[next];
    if (w.text().slice(a.start, a.start + shown.length) !== shown) { setAlt(null); return; }
    w.replaceParagraph(a.start, a.start + shown.length, text);
    setAlt({ ...a, k: next });
    cues.variantFlip(next + 1, xOfEl(root.current));
    w.mark();
  };
  const endAlt = (use: boolean) => {
    const w = writer.current, a = altNow.current;
    if (!w || !a) return;
    if (!a.list.length) { setAlt(null); return; }
    if (!use && a.k >= 0) flipAlt(-1); // back to the original
    const full = w.text();
    if (use && a.k >= 0) { saveLetter(full); settleRef.current(); measureAxes(); cues.accept(xOfEl(root.current)); }
    else cues.reject(xOfEl(root.current));
    setAlt(null);
  };
  useEffect(() => {
    if (!alt?.list.length) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "ArrowRight" || e.key === "ArrowLeft") { e.preventDefault(); flipAlt((altNow.current?.k ?? -1) + (e.key === "ArrowRight" ? 1 : -1)); }
      else if (e.key === "Enter") { e.preventDefault(); endAlt(true); }
      else if (e.key === "Escape") { e.preventDefault(); e.stopPropagation(); endAlt(false); }
    };
    addEventListener("keydown", onKey, true);
    return () => removeEventListener("keydown", onKey, true);
  }, [alt?.list.length]); // eslint-disable-line react-hooks/exhaustive-deps
  /** Cover v4 D2: a requirement card's Swap evidence, an aim over its paragraph. */
  const swapPara = (axis: number, bullet: string) => {
    const w = writer.current, ax = axesData?.axes.find((x) => x.id === axis);
    if (!w || !ax) return;
    const sp = spansOf(w.text())[ax.para];
    if (!sp) return;
    if (sentences(sp.text).every((x) => locks.current.has(x.trim()))) { cues.reject(xOfEl(root.current)); return; }
    setPicked(null);
    void aimRange(sp.start, sp.end, `bullet:${bullet}`, -1);
  };
  const undoAim = () => {
    const w = writer.current, g = aimed;
    if (!w || !g || g.refused) return;
    const full = w.text();
    if (full.slice(g.at, g.at + g.next.length) !== g.next) { setAimed(null); return; }
    const next = w.replaceParagraph(g.at, g.at + g.next.length, g.old);
    saveLetter(next);
    if (g.evidence) forget(g.evidence);
    setAimed(null);
    cues.reject(xOfEl(root.current));
    w.mark();
  };
  /** The sentence under a point of the shown text, or at the knob. */
  const sentenceAtKnob = () => {
    const w = writer.current;
    if (!w) return -1;
    const at = Math.max(0, w.knobOffset() - 1);
    return sentenceSpans(w.text()).findIndex((sp) => at >= sp.start && at <= sp.end);
  };
  const frame = useRef<HTMLElement>(null);
  const writer = useRef<ReturnType<typeof createWriter> | null>(null);
  const baseRef = useRef(base);
  baseRef.current = base;
  const claims = useRef(new Map<number, string>((initialChecks ?? []).flatMap((c, i) => (c.supported || unchecked(c) ? [] : [[i, reasonOf(c.unsupported)] as [number, string]]))));
  const cap = useRef<Cap | null>(null);
  /** Passes asked for so far, the settle-check timer, and the text last checked. */
  /** A pass has written words in this writer (so a draft from nothing now is a Regenerate). */
  const wrote = useRef(false);
  const settle = useRef(0);
  const lastChecked = useRef(initial ?? "");
  /** Stops pre-written (by snapped dials and kept text), those in flight, the last steering seen, and whether to stop. */
  const pre = useRef<{ done: Set<string>; flying: Map<string, AbortController>; last?: Dials; at?: string; off?: boolean }>({ done: new Set(), flying: new Map() });
  /** Where the stream now arriving comes from, shown on the playhead (data-source), never as words. */
  const showSource = (src: CoverSource | null) => {
    const h = frame.current?.querySelector<HTMLElement>(".sp-main");
    if (!h) return;
    if (src) h.dataset.source = src; else delete h.dataset.source;
  };
  /** Sentences the claim check backed (the fact-check reader draws them green). */
  const backed = useRef(new Set<number>((initialChecks ?? []).flatMap((c, i) => (c.supported ? [i] : []))));
  const [flagged, setFlagged] = useState<[number, string][]>(() => [...claims.current.entries()]);
  const [error, setError] = useState<string | null>(null);
  // Cover v7 select to steer: what the last selection did (streaming, a refusal, a gap question), and its undo.
  const [sel, setSel] = useState<SelState | null>(null);
  const selCtl = useRef<AbortController | null>(null);
  const selTimer = useRef(0);
  const selCache = useRef(new Map<string, string>());
  const [selDeltas, setSelDeltas] = useState<Record<number, number | null>>({});
  const selUndo = useRef<{ before: string; after: string; old: string; next: string } | null>(null);
  /**
   * Steers by a selection: letter words (source "letter", the range [a, b) of the letter) or an ad phrase ("ad", no
   * range). The one or two sentences at it re-form in place as Cerebras streams; new words are marked; Esc or ⌘Z puts
   * the letter back. Works on a finished letter: no knob involved. A newer selection cancels this one.
   */
  const steerBySelection = async (span: string, source: "letter" | "ad" | "research", a = -1, b = -1) => {
    const w = writer.current;
    if (!w || !select || w.generating()) return;
    const full = w.text();
    let before = full, para = "", after = "";
    if (a >= 0) {
      const hit = sentenceSpans(full).filter((s) => s.end > a && s.start < b).slice(0, 2);
      if (!hit.length) return;
      const s0 = hit[0].start, s1 = hit[hit.length - 1].end;
      if (hit.some((s) => locks.current.has(full.slice(s.start, s.end).trim()))) { setSel({ state: "refused", reason: "That sentence is locked" }); return; }
      before = full.slice(0, s0); para = full.slice(s0, s1); after = full.slice(s1);
    }
    selCtl.current?.abort();
    const ac = new AbortController();
    selCtl.current = ac;
    // A finished letter keeps its knob at the end through every interim text (the owner's case: a knob mid-letter
    // hides what follows it).
    const atEnd = w.knobOffset() >= full.trimEnd().length;
    const show = (t: string) => w.showText(t, atEnd);
    const key = `${source}|${span}|${para || full}`;
    const cached = selCache.current.get(key);
    const put = (start: number, end: number, next: string, final: boolean) => {
      const now = full.slice(0, start) + next + full.slice(end);
      show(now);
      markNew(full.slice(start, end), next, start);
      if (final) {
        selUndo.current = { before: full, after: now, old: full.slice(start, end).trim(), next: next.trim() };
        saveLetter(now);
        settleRef.current();
        measureMargin();
        // The map's fills move by the new reading; inside the dead band they say "same".
        const was = axesNow.current;
        measureAxes((got) => setSelDeltas(Object.fromEntries(got.axes.map((a) => [a.id, was?.axes.find((x) => x.id === a.id) ? Math.round((a.value - was.axes.find((x) => x.id === a.id)!.value) * 1000) / 1000 : null]))));
      }
    };
    if (cached !== undefined) {
      const [s, e, text] = JSON.parse(cached) as [number, number, string];
      put(s, e, text, true);
      setSel({ state: "done", span });
      return;
    }
    setSel({ state: "streaming", span });
    const t0 = performance.now();
    let start = before.length, end = start + para.length, got = "", first = -1;
    try {
      for await (const e of select(dialsOf(baseRef.current, []), { before, para, after, themes: [{ span: span.slice(0, 300), source }], locked: [...locks.current].slice(0, 20) }, ac.signal)) {
        if (ac.signal.aborted || w.text() !== (got ? full.slice(0, start) + got + reformTail(full.slice(start, end), got) + full.slice(end) : full)) return;
        if (e.type === "scope") { start = e.start; end = e.end; }
        else if (e.type === "token") {
          if (first < 0) first = performance.now() - t0;
          got += e.text;
          // The sentence re-forms: the new words so far, then what is left of the old one past them.
          const shown = got + reformTail(full.slice(start, end), got);
          show(full.slice(0, start) + shown + full.slice(end));
          markNew(full.slice(start, end), got, start);
        } else if (e.type === "done") {
          if (e.gap) { restoreTo(full); setSel({ state: "gap", requirement: e.gap.requirement, span }); return; }
          if (!e.text) { restoreTo(full); setSel({ state: "refused", reason: refusedLine(e.refused), span }); if (e.refused === "cap") setFastSpent(true); return; }
          const old = full.slice(start, end);
          const lead = old.match(/^\s*/)![0], tail = old.match(/\s*$/)![0];
          const next = lead + e.text.trim() + tail;
          if (selCache.current.size > 32) selCache.current.clear();
          selCache.current.set(key, JSON.stringify([start, end, next]));
          put(start, end, next, true);
          setSel({ state: "done", span, firstMs: Math.round(first), micro: e.micro_usd });
          cues.accept(xOfEl(root.current));
          return;
        }
      }
      if (!ac.signal.aborted) { restoreTo(full); setSel({ state: "refused", reason: refusedLine(undefined), span }); }
    } catch {
      if (!ac.signal.aborted) { restoreTo(full); setSel({ state: "refused", reason: refusedLine("error"), span }); }
    } finally {
      if (selCtl.current === ac) selCtl.current = null;
    }
  };
  /** The owner's letter highlights as fan spokes (at most 3, newest first), named by their words. */
  const ownSpokes = () => emphNow.current.filter((e) => e.source === "letter").slice(-3).reverse()
    .map((e) => ({ id: e.id, name: `More: ${e.span.trim().split(/\s+/).slice(0, 3).join(" ")}` }));
  /** A highlight chosen in the fan: one size stronger, and the sentence at it rewritten around it now. */
  const leanOnHighlight = (id: string) => {
    const e = emphNow.current.find((x) => x.id === id);
    if (!e) return;
    const n = Math.min(3, e.strength + 1);
    setEmph((l) => l.map((x) => (x.id === id ? { ...x, strength: n, revs: 0 } : x)));
    cues.variantFlip(n, xOfEl(root.current));
    const at = spanOfLoose(writer.current?.text() ?? "", e.span);
    if (at) window.setTimeout(() => void steerBySelection(e.span, "letter", at[0], at[1]), 0);
  };
  const restoreTo = (full: string) => { const w = writer.current; w?.showText(full, w.knobOffset() >= w.text().trimEnd().length); clearNew(); };
  const undoSelection = () => {
    const u = selUndo.current, w = writer.current;
    if (!u || !w) return false;
    // The letter as it was; or, if something else changed it since (an emphasis, a check), the old sentences put back
    // where the new ones still stand.
    const cur = w.text();
    const back = cur === u.after ? u.before : u.next && cur.includes(u.next) ? cur.replace(u.next, u.old) : null;
    if (back === null) { selUndo.current = null; return false; }
    w.showText(back, w.knobOffset() >= cur.trimEnd().length);
    saveLetter(back);
    settleRef.current();
    measureMargin();
    clearNew();
    selUndo.current = null;
    setSel(null);
    cues.reject(xOfEl(root.current));
    return true;
  };
  useEffect(() => {
    // Esc or ⌘Z / Ctrl+Z puts back the letter from before the last selection's rewrite (not inside a field).
    const onKey = (e: KeyboardEvent) => {
      if (e.target instanceof Element && e.target.closest("input, textarea, [contenteditable='true']")) return;
      if (selCtl.current && e.key === "Escape") { e.preventDefault(); selCtl.current.abort(); selCtl.current = null; setSel(null); return; }
      if ((e.key === "Escape" || ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "z" && !e.shiftKey)) && undoSelection()) e.preventDefault();
    };
    // Capture, and the default prevented: the Jobs view's Esc (close the writer) runs first otherwise and unmounts it.
    window.addEventListener("keydown", onKey, true);
    return () => window.removeEventListener("keydown", onKey, true);
  });
  /** New words of `next` (not in `old`) marked in the letter's text node from `at`, with the CSS Highlight API. */
  const markNew = (old: string, next: string, at: number) => {
    const node = root.current?.querySelector(".sp-text")?.firstChild;
    const hl = (globalThis as { CSS?: { highlights?: Map<string, unknown> } }).CSS?.highlights;
    const H = (globalThis as { Highlight?: new (...r: Range[]) => unknown }).Highlight;
    if (!node || node.nodeType !== Node.TEXT_NODE || !hl || !H) return;
    const had = new Set(old.toLowerCase().match(/[\p{L}\p{N}'%$]+/gu) ?? []);
    const ranges: Range[] = [];
    for (const m of next.matchAll(/[\p{L}\p{N}'%$]+/gu)) {
      if (had.has(m[0].toLowerCase())) continue;
      const r = document.createRange();
      const s = at + m.index!, e = s + m[0].length;
      if (e > (node.textContent ?? "").length) break;
      r.setStart(node, s); r.setEnd(node, e);
      ranges.push(r);
    }
    hl.set("sp-new", new H(...ranges));
  };
  const clearNew = () => { (globalThis as { CSS?: { highlights?: Map<string, unknown> } }).CSS?.highlights?.delete("sp-new"); };
  /** Cover v4 E3: today's fast-model share is spent (endings or a lean said so): said once, plainly. */
  const [fastSpent, setFastSpent] = useState(false);
  // Cover v5: the next draft from nothing goes to the fast model (the limit card's "Write a fast draft"); fastOut is
  // its share spent too.
  const fastNext = useRef(false);
  const [fastOut, setFastOut] = useState(false);
  /** Cover v3: today's letters, as the last done said, and the refusal when they ran out. */
  const [letters, setLetters] = useState<Cap | null>(null);
  const [limited, setLimited] = useState<{ limit: number | null } | null>(null);
  const [menuOpen, setMenuOpen] = useState(false);
  const [copied, setCopied] = useState(false);
  const [empty, setEmpty] = useState(!initial);
  const emptyNow = useRef(!initial);
  /** Set when a pass ends: how its claim check came out. */
  const [frameOf, setFrameOf] = useState<CoverLetterFrame | null>(initialLetter ?? null);
  const [facts, setFacts] = useState<{ facts: CompanyFact[]; unverified: string[]; error?: string } | null>(
    initialLetter?.facts ? { facts: initialLetter.facts, unverified: [] } : null);
  // The count of flags when a check last answered; null while a pass writes (only its re-render matters now).
  const [checked, setChecked] = useState<number | null>(initial ? claims.current.size : null);
  /** Cover v4: a settle check is in flight ("Checking…"), and the one the Checks panel can ask for now. */
  const [checking, setChecking] = useState(false);
  const checkNow = useRef<() => void>(() => {});
  /** The flagged sentence under the pointer gives its reason as the text's title (one read per pointer move). */
  // Cover v4 D3: what each sentence stands on (the stream's draws: its nearest CV line and the requirement it answers
  // most), for the hover; the claim check's flag, when there is one, is said first.
  const grounds = useRef(new Map<number, { bullet: string | null; req?: string }>());
  const reqNames = useRef<string[]>([]);
  const hoverReason = (el: HTMLElement, x: number, y: number) => {
    const i = sentenceAt(el, x, y);
    if ((i < 0 ? null : i) !== hovered) { if (i >= 0) { window.clearTimeout(hoverOff.current); setHovered(i); } else leaveSoon(); }
    const why = i < 0 ? null : groundOf(i, flagged, grounds.current.get(i), facts?.facts ?? [], sentences(el.textContent ?? "")[i] ?? "");
    if (why) el.title = why; else el.removeAttribute("title");
  };
  /** Brings the page to a sentence the side panel names (a flag, a fact's use). */
  const showSentence = (i: number) => {
    const spans = sentenceSpans(writer.current?.text() ?? "");
    if (!spans[i]) return;
    setPicked(i);
    root.current?.scrollIntoView?.({ block: "center", behavior: "smooth" });
  };
  // Cover v3 C2: the paragraphs shown in full, for the margin handles; measured again only when one is added, the
  // letter is rewritten or the page changes width (never per word while the playhead moves).
  const [margin, setMargin] = useState<{ paras: Paragraph[]; column: { left: number; right: number }; width: number } | null>(null);
  const marginKey = useRef("");
  const marginTimer = useRef(0);
  // Cover v3 C2+C3: the job's axes, what was asked on each, the last steer's measured change, the lean in flight,
  // the ghost under a paragraph, and the paragraph a hovered axis would rewrite.
  const [axesData, setAxesData] = useState<CoverAxesData | null>(null);
  const axesNow = useRef<CoverAxesData | null>(null);
  const [requested, setRequested] = useState<Record<number, number>>({});
  const [deltas, setDeltas] = useState<Record<number, number | null>>({});
  const [busy, setBusy] = useState<number | null>(null);
  const [ghost, setGhost] = useState<Ghost | null>(null);
  const [ruleFor, setRuleFor] = useState<number | null>(null);
  const leans = useRef(new Map<string, { text?: string; refused?: string }>());
  const leanCtl = useRef<AbortController | null>(null);
  const measureTimer = useRef(0);
  /** Measures the letter on its axes once it rests; `after` gets the new reading (for a steer's delta). */
  // QA 15:30: the axes were measured only when a letter finished, so a letter being written showed "Reading the
  // job's themes" throughout, and a failed call left it there for good. Now: measured once the first sentence or so
  // is in, again every few seconds while the writer runs (the embedder only), and a failure says so with Retry.
  const [axesFailed, setAxesFailed] = useState(false);
  // The axes show while a letter is written, but a steer waits until it rests: a lean rewrites a whole paragraph.
  const [writing, setWriting] = useState(false);
  /** Cover v6: Letter (the default: letter, knob, fan, boxes, status line) or Plan (cards, checks, facts, tools). */
  const [view, setView] = useState<"letter" | "plan">(readCoverView);
  const plan = view === "plan";
  const [menuAt, setMenuAt] = useState<{ x: number; y: number; i: number } | null>(null);
  const demoRoot = useCallback(() => frame.current, []);
  /** Cover v6: the spokes for the knob's current rest (the letter they were written for, and the span they replace). */
  const fan = useRef<{ key: string; rest: Rest; base: string; list: Spoke[]; best?: string; ac: AbortController; previewing: boolean;
    state: "pending" | "ready" | "empty"; line?: string } | null>(null);
  const askSpokesNow = useRef<() => void>(() => {});
  /** The spokes key for the knob's rest now (null: no rest), to tell a pending call for this rest from a stale one. */
  const spokeKeyNow = () => {
    const ww = writer.current, full = ww?.text() ?? "";
    const r = ww ? restAt(full, ww.knobOffset()) : null;
    return r ? spokeKey(full, r) : null;
  };
  const fanTimer = useRef(0);
  const [fanReady, setFanReady] = useState(0);
  const axesBusy = useRef(false);
  const lastLive = useRef(0);
  const askAxes = (after?: (got: CoverAxesData) => void) => {
    const text = writer.current?.text() ?? "";
    if (!axes || !text.trim()) return;
    axesBusy.current = true;
    askMeter();
    readAxes!(text).then((got) => { axesNow.current = got; setAxesData(got); setAxesFailed(false); after?.(got); },
      () => { if (!axesNow.current) setAxesFailed(true); }).finally(() => { axesBusy.current = false; });
  };
  const measureAxes = (after?: (got: CoverAxesData) => void) => {
    window.clearTimeout(measureTimer.current);
    measureTimer.current = window.setTimeout(() => askAxes(after), after ? 0 : 400);
  };
  /** While the writer runs: a reading as soon as there is a sentence or two, then at most every 3 s. */
  const measureLive = () => {
    const now = performance.now();
    if (!axes || axesBusy.current || now - lastLive.current < (axesNow.current ? 3000 : 600)) return;
    if ((writer.current?.text() ?? "").split(/\s+/).length < 12) return;
    lastLive.current = now;
    askAxes();
  };
  /** Leans paragraph `i` on axis `id`. A preview shows the ghost; otherwise it is put in, kept, checked and measured. */
  const leanPara = async (i: number, id: number, pull: number, preview: boolean) => {
    const w = writer.current;
    if (!w || !lean) return;
    const sp = spansOf(w.text())[i];
    if (!sp) return;
    // A paragraph whose every sentence is locked is not rewritten (the bar #1); otherwise its locked sentences are put
    // back word for word into whatever comes back (keepLocked).
    if (sentences(sp.text).every((x) => locks.current.has(x.trim()))) {
      setGhost({ i, state: "refused", old: sp.text, reason: "every sentence in it is locked", axis: id, pull });
      cues.reject(xOfEl(root.current));
      return;
    }
    const key = `${id}|${pull}|${sp.text}`;
    let got = leans.current.get(key);
    if (!got) {
      leanCtl.current?.abort();
      const ac = new AbortController();
      leanCtl.current = ac;
      setGhost({ i, state: "loading", old: sp.text, axis: id, pull });
      setBusy(id);
      try {
        const full = w.text();
        got = await lean(dialsOf(baseRef.current, []), full.slice(0, sp.start), sp.text, full.slice(sp.end), id, pull, ac.signal);
      } catch {
        got = { refused: "the fast model did not answer" };
      } finally {
        if (leanCtl.current === ac) { leanCtl.current = null; setBusy(null); }
      }
      if (ac.signal.aborted) return;
      if (got.text && echoesPrompt(got.text, w.text().slice(sp.end))) got = { refused: "the rewrite repeated the prompt" };
      if (leans.current.size > 32) leans.current.clear();
      leans.current.set(key, got);
    }
    if (!got.text) {
      if (got.refused === "cap") setFastSpent(true);
      setGhost({ i, state: "refused", old: sp.text, reason: got.refused ?? "no rewrite", axis: id, pull });
      setRequested((r) => ({ ...r, [id]: 0 }));
      return;
    }
    const next = keepLocked(sp.text, got.text, locks.current);
    if (preview) setGhost({ i, state: "preview", old: sp.text, next, axis: id, pull });
    else await putIn(i, sp.text, next, id, pull);
  };
  const putIn = async (i: number, from: string, to: string, id: number, pull: number) => {
    const w = writer.current;
    if (!w) return;
    const sp = spansOf(w.text())[i];
    if (!sp || sp.text !== from) return;
    const before = axesNow.current?.axes.find((a) => a.id === id);
    const full = w.replaceParagraph(sp.start, sp.end, to);
    saveLetter(full);
    settleRef.current();
    measureMargin();
    setGhost({ i, state: "applied", old: from, next: to, axis: id, pull });
    cues.accept(xOfEl(root.current));
    setRequested((r) => ({ ...r, [id]: pull }));
    // The bar moves by the changed paragraph's measure (cover-axes-signal: about 3.5x the letter's); within the dead
    // band it reads "no change", so a paraphrase never looks like a steer.
    measureAxes((got) => {
      const now = got.axes.find((a) => a.id === id);
      if (!now || !before) return;
      const d = now.para === before.para ? now.para_value - before.para_value : now.value - before.value;
      setDeltas((x) => ({ ...x, [id]: Math.round(d * 1000) / 1000 }));
    });
  };
  const undoLean = async () => {
    const g = ghost, w = writer.current;
    if (!g || g.state !== "applied" || !g.next || !w) return;
    const sp = spansOf(w.text())[g.i];
    if (!sp || sp.text !== g.next.trim()) { setGhost(null); return; }
    const full = w.replaceParagraph(sp.start, sp.end, g.old);
    saveLetter(full);
    settleRef.current();
    measureMargin();
    setGhost(null);
    cues.reject(xOfEl(root.current));
    setRequested((r) => ({ ...r, [g.axis]: 0 }));
    setDeltas((x) => ({ ...x, [g.axis]: null }));
    measureAxes();
  };
  const settleRef = useRef<() => void>(() => {});
  const measureMargin = () => {
    window.clearTimeout(marginTimer.current);
    marginTimer.current = window.setTimeout(() => {
      const w = writer.current, r = root.current;
      if (!w || !r) return;
      setMargin({ paras: w.paragraphs(), column: w.column(), width: r.clientWidth || 640 });
    }, 120);
  };

  // Focus mode (owner ask): the writer fills the screen, dark, like Spaceship. A manual popover puts the section in the
  // top layer without moving it in the DOM, so the letter, the knob and any stream stay as they are; Esc leaves.
  const [focus, setFocus] = useState(false);
  /** Spaceship parity: future knobs are tracked or pinned in the right gutter; the aside yields it meanwhile. */
  const [gutter, setGutter] = useState(false);
  /** Cover release 2 W1: how many of the job's top requirements the letter shows (requirement pins). */
  const [covers, setCovers] = useState<{ covered: number; total: number; labels: string[] } | null>(null);
  /** W3: the last passes, newest last, each with what steered it; one is restored by a click. */
  // A saved letter opened again is the first version: without it one steered pass made a strip of one, not shown,
  // and the letter as it was could not be had back (found in the live e2e).
  const [versions, setVersions] = useState<{ text: string; leads: string[]; controls: string[] }[]>(() => (initial?.trim() ? [{ text: initial, leads: [], controls: [] }] : []));
  const [shownText, setShownText] = useState(initial ?? "");
  /** W5: the pass (by count) a steered continuation was cut short in, before an unsupported claim. */
  const passes = useRef(0);
  const [trimmedIn, setTrimmedIn] = useState(-1);
  useEffect(() => {
    const on = () => setTrimmedIn(passes.current + 1);
    addEventListener(TRIMMED_EVENT, on);
    return () => removeEventListener(TRIMMED_EVENT, on);
  }, []);
  // Owner 10:40 item 6: the tour, once on the first written letter, and again from "?".
  const [tour, setTour] = useState<{ asked: boolean } | null>(null);
  useEffect(() => {
    // Once the first letter rests on the page; the ghost demo plays under step 1 (select to rewrite).
    if (empty || writing || plan || seenTour()) return;
    const t = window.setTimeout(() => setTour((x) => x ?? { asked: false }), 600);
    return () => window.clearTimeout(t);
  }, [empty, writing, plan]);
  useEffect(() => {
    const f = frame.current;
    if (!f || typeof f.showPopover !== "function") return;
    // The attribute only while in focus: an unopened popover is display: none.
    if (focus) { f.popover = "manual"; if (!f.matches(":popover-open")) f.showPopover(); }
    else if (f.popover) { if (f.matches(":popover-open")) f.hidePopover(); f.removeAttribute("popover"); }
  }, [focus]);
  useEffect(() => {
    if (!focus) return;
    const onKey = (e: KeyboardEvent) => { if (e.key === "Escape") { e.preventDefault(); setFocus(false); } };
    addEventListener("keydown", onKey);
    return () => removeEventListener("keydown", onKey);
  }, [focus]);

  useEffect(() => {
    const r = root.current, f = frame.current;
    if (!r || !f) return;
    startSound();
    const q = <T extends Element>(s: string) => f.querySelector<T>(s)!;
    const flag = () => setFlagged([...claims.current.entries()].sort((a, b) => a[0] - b[0]));
    const w = createWriter({
      root: r, text: q(".sp-text"), boxes: q<HTMLElement>(".sp-boxes"), handle: q<HTMLButtonElement>(".sp-main"), futureLinks: q<SVGPathElement>(".sp-future-links"),
      tunedLink: q<SVGPathElement>(".sp-tuned-link"), hud: q<SVGGElement>(".sp-hud"), knobLayer: q(".sp-layer"),
      template: q<HTMLTemplateElement>("template"), cursor: q(".sp-cursor"), status: q(".sp-status"), scrub: q(".sp-scrub"), chips: q(".sp-chips"),
    }, {
      // Cover v4 (owner): no free-floating dial knobs on this surface; tone and length live under Style only.
      dimensions: [],
      parity,
      onGutter: setGutter,
      onCovers: (c) => setCovers(c.total ? c : null),
      onPass: (p) => { passes.current += 1; setVersions((v) => [...v.filter((x) => x.text !== p.text), p].slice(-VERSIONS)); setShownText(p.text); },
      initial,
      reveal,
      calls: () => (cap.current ? `${cap.current.left}/${cap.current.limit}` : undefined),
      locked: () => lockedSpans(writer.current?.text() ?? initial ?? ""),
      emphasised: () => boxesIn(writer.current?.text() ?? "", emphNow.current),
      unsupported: () => {
        const spans = sentenceSpans(writer.current?.text() ?? initial ?? "");
        return [...claims.current.keys()].flatMap((i) => (spans[i] ? [spans[i]] : []));
      },
      onSteer: prewrite && ((keptOf, controls, take) => {
        // Pre-write the stop the steering is on and the next one along the way it is moving, before the knob rests.
        // The tailor decides whether its budget allows (lowest priority); a refusal for money stops asking. Runs on
        // every pointer move of a future knob, so it does nothing more until the snapped stop changes.
        const pw = pre.current;
        if (pw.off) return;
        const now = dialsOf(baseRef.current, controls);
        const stops = [snapDials(now)];
        const prev = pw.last;
        pw.last = now;
        if (prev) {
          // The next stop along the way the knob is moving, by the dial that moved most.
          const keys = ["warmth", "technical", "length"] as const;
          const k = keys.reduce((a, b) => (Math.abs(now[b] - prev[b]) > Math.abs(now[a] - prev[a]) ? b : a));
          const dir = Math.sign(now[k] - prev[k]);
          const n = dir ? nextStop(now, k, dir) : null;
          if (n) stops.push(n);
        }
        const at = stops.map((d) => `${d.warmth}|${d.technical}|${d.length}`).join(" ");
        if (at === pw.at) return;
        const kept = keptOf();
        if (!kept.trim()) return;
        const keyOf = (d: Dials) => `${d.warmth}|${d.technical}|${d.length}|${kept}`;
        const wanted = new Set(stops.map(keyOf));
        const fresh = stops.filter((d) => !pw.done.has(keyOf(d)) && !pw.flying.has(keyOf(d)));
        // Prewrites are the lowest priority: they take only the writer's spare calls this second (peak cap 3/s), and
        // a move that got none is tried again on the next one.
        const granted = fresh.length ? take(fresh.length) : 0;
        if (fresh.length && !granted) return;
        pw.at = at;
        for (const [key, ac] of pw.flying) if (!wanted.has(key)) { ac.abort(); pw.flying.delete(key); }
        fresh.slice(0, granted).forEach((d) => {
          const key = keyOf(d);
          const ac = new AbortController();
          pw.flying.set(key, ac);
          prewrite(d, kept, ac.signal).then((r) => {
            if (r.prewritten) { pw.done.add(key); if (pw.done.size > 64) pw.done.clear(); }
            else if (r.reason === "cap") pw.off = true;
          }, (err) => { if (err instanceof ApiRequestError && err.status === 429) pw.off = true; }).finally(() => { if (pw.flying.get(key) === ac) pw.flying.delete(key); });
        });
      }),
      fan: spokes && {
        // Owner 03:50: a hold always opens the fan. With no spokes for this rest yet it asks at once and shows that it is
        // finding them (filled in when they arrive); with none to offer it says why in one line.
        dimensions: () => {
          const f = fan.current;
          // Cover v7: the owner's own highlights are spokes too, for strength only (choose one: lean on it harder).
          const own = ownSpokes().map((o) => ({ name: o.name, kind: "scale" as const, low: "", high: "more" }));
          if (!f || f.list.length === 0) {
            // Asked again unless this rest's call is in flight (askSpokes keeps a pending call with the same key; a
            // pending call for another rest is stale and is replaced, so the fan cannot wait on an answer it drops).
            if (!f || f.state !== "pending" || f.key !== spokeKeyNow()) askSpokesNow.current();
            const g = fan.current;
            return [{ name: g?.state === "empty" ? g.line ?? NOTHING_NEW : g ? FINDING : NO_REST, kind: "scale" as const, low: "", high: "" }, ...own];
          }
          return [...f.list.map((s) => ({ name: s.label, kind: "scale" as const, low: "less", high: "more" })), ...own];
        },
        best: () => { const f = fan.current; const i = f?.list.findIndex((s) => s.id === f.best) ?? -1; return i >= 0 ? i : undefined; },
        preview: (d) => {
          const f = fan.current, ww = writer.current;
          if (!f || !ww) return;
          const s = d && f.list.find((x) => x.label === d.name);
          f.previewing = !!s;
          ww.showText(s ? withSpoke(f.base, f.rest, s.text) : f.base);
          if (s) cues.variantFlip(f.list.indexOf(s), xOfEl(root.current));
        },
        choose: (d) => {
          const mine = ownSpokes().find((o) => o.name === d.name);
          if (mine) { leanOnHighlight(mine.id); return true; }
          const f = fan.current, ww = writer.current;
          const s = f?.list.find((x) => x.label === d.name);
          if (!f || !ww || !s) return true; // a status line, not a spoke: the knob goes and nothing changes
          const next = ww.showText(withSpoke(f.base, f.rest, s.text));
          fan.current = null;
          setFanReady(0);
          saveLetter(next);
          cues.rewriteLanded(xOfEl(root.current));
          settleRef.current(); // the claim check runs on the kept letter once it settles
          w.mark();
          measureMargin();
          measureAxes();
          return true;
        },
      },
      variants: variants && ((before, ending, signal) => variants(dialsOf(baseRef.current, []), before, ending, signal)),
      // The tailor's sums at the length dial: at the target the letter has ended, and it is not topped up.
      length: () => letterLength(baseRef.current.length),
      onVariant: (at, v) => {
        // The taken ending's own claim check marks its sentence (no new call).
        const spans = sentenceSpans(writer.current?.text() ?? "");
        const i = spans.findIndex((sp) => at < sp.end);
        if (i < 0) return;
        // An ending whose check never ran is no verdict: its sentence reads as not checked yet (cover v4 A2).
        if (unchecked(v)) { claims.current.delete(i); backed.current.delete(i); }
        else if (v.supported) { claims.current.delete(i); backed.current.add(i); }
        else { claims.current.set(i, reasonOf(v.unsupported)); backed.current.delete(i); }
        flag();
        setChecked(claims.current.size);
      },
      backed: () => {
        const spans = sentenceSpans(writer.current?.text() ?? initial ?? "");
        return [...backed.current].flatMap((i) => (spans[i] && !claims.current.has(i) ? [spans[i]] : []));
      },
      autoplay: !initial,
      // Two failed passes in a row (cover v3): the writer stops asking until the owner does.
      onFastSpent: () => { setFastSpent(true); cues.limitReached(xOfEl(root.current)); },
      onStopped: () => { measureAxes(); measureMargin(); },
      onGiveUp: (err) => setError(`${err instanceof Error && err.message ? err.message : "The writer stopped"}. It tried twice; steer or drag back to try again.`),
      // Called on every word the knob crosses: React hears only when one of these flips.
      onText: (full, shown) => {
        if (!full !== emptyNow.current) { emptyNow.current = !full; setEmpty(!full); }
        // Paragraphs shown in full: their ends, by word, against the words shown. Cheap; measured only on a change.
        let n = 0, words = 0, upTo = 0;
        for (const m of full.matchAll(/[^\n]+(?:\n(?!\n)[^\n]*)*/g)) {
          words += m[0].split(/\s+/).filter(Boolean).length;
          if (words > shown) break;
          n++; upTo = m.index + m[0].length;
        }
        const key = `${n}|${full.slice(0, upTo).length}|${full.slice(0, 40)}`;
        if (key !== marginKey.current) { marginKey.current = key; measureMargin(); }
      },
      source: {
        async *complete(prefix, steering, signal) {
          // A draft from nothing over a letter that was shown (a saved one, or a pass that wrote words) is a Regenerate:
          // a new letter. The writer's own retry of a pass that wrote nothing is not (review cover-v3-B #1).
          const fast = !prefix && fastNext.current;
          fastNext.current = false;
          const fresh = !prefix && (wrote.current || !!initial || fast);
          window.clearTimeout(settle.current);
          setError(null);
          setChecked(null);
          showSource(null);
          // A write may take a pre-written stop (single use), and moves the kept text: forget what was asked for.
          pre.current.at = undefined;
          pre.current.done.clear();
          let first = true;
          setWriting(true);
          if (!prefix) setParaFlags([]); // a new letter: its own flags, if any, come with it
          // Cover v4 A1: words that restart the letter, or the half sentence at the anchor, are dropped, not appended.
          const splice = createSplice(prefix);
          const lead = (t: string) => {
            // A pass that continues mid-sentence starts on a space, whatever the model sent.
            if (first && prefix && !/\s$/.test(prefix) && !/^\s/.test(t)) t = " " + t;
            // ...and after a space, never a second one (a dropped repeat leaves the space that came before it).
            else if (first && prefix && /\s$/.test(prefix)) t = t.replace(/^[ \t]+/, "");
            first = false;
            return t;
          };
          try {
            for await (const e of write(dialsOf(baseRef.current, steering.controls), prefix, signal, fresh, fast || undefined, steerWire(steering))) {
              if (signal.aborted) return;
              if (e.type === "token") {
                measureLive();
                const t = splice.push(e.text);
                if (!t) continue;
                wrote.current = true;
                yield lead(t);
              } else if (e.type === "source") {
                showSource(e.provider);
              } else if (e.type === "facts") {
                setFacts({ facts: e.facts, unverified: e.unverified, ...(e.error ? { error: e.error } : {}) });
              } else if (e.type === "draws") {
                const best = e.reqs?.length ? e.reqs.indexOf(Math.max(...e.reqs)) : -1;
                grounds.current.set(e.sentence, { bullet: e.bullet, ...(best >= 0 && reqNames.current[best] ? { req: reqNames.current[best] } : {}) });
              } else if (e.type === "flag") {
                const { para, message } = e;
                setParaFlags((l) => [...l.filter((f) => f.para !== para), { para, message }]);
              } else if (e.type === "requirements") {
                reqNames.current = e.list;
              } else if (e.type === "cancel") {
                for (const k of [...grounds.current.keys()]) if (k >= e.from) grounds.current.delete(k);
                for (const k of [...claims.current.keys()]) if (k >= e.from) claims.current.delete(k);
                for (const k of [...backed.current]) if (k >= e.from) backed.current.delete(k);
                flag();
              } else if (e.type === "claim") {
                const was = claims.current.has(e.sentence);
                if (e.ok) { claims.current.delete(e.sentence); backed.current.add(e.sentence); if (was) cues.claimCleared(xOfEl(root.current)); }
                else { claims.current.set(e.sentence, e.reason ?? "Not in your CV or the ad."); backed.current.delete(e.sentence); if (!was) cues.claimFlagged(xOfEl(root.current)); }
                flag();
                w.mark();
              } else if (e.type === "done") {
                const rest = splice.end();
                if (rest) { wrote.current = true; yield lead(rest); }
                if (e.cap) { cap.current = e.cap; setLetters(e.cap); }
                setLimited(null);
                if (prefix) { cues.rewriteLanded(xOfEl(root.current)); setEmph((l) => decayed(l)); }
                // A rewrite past the knob was not checked in the stream: check the letter once it has settled.
                if (prefix && check) settle.current = window.setTimeout(() => void settleCheck(), SETTLE_CHECK_MS);
                if (e.letter) setFrameOf(e.letter);
                setChecked(claims.current.size);
                measureAxes();
              }
            }
            if (!signal.aborted) { const rest = splice.end(); if (rest) { wrote.current = true; yield lead(rest); } }
          } catch (err) {
            if (!signal.aborted) setError(err instanceof Error ? err.message : "The writer stopped");
            // live-final: a spent day (or month) cap is not retried; the writer's clock stops until a new ask.
            if (isCap(err)) (err as { final?: boolean }).final = true;
            if (err instanceof ApiRequestError && String(err.code) === "letters") setLimited({ limit: Number(/(\d+)/.exec(err.message)?.[1]) || null });
            if (err instanceof ApiRequestError && String(err.code) === "fast_spent") { setFastOut(true); setLimited((l) => l ?? { limit: null }); cues.limitReached(xOfEl(root.current)); }
            if (isCap(err)) cues.limitReached(xOfEl(root.current));
            throw err;
          } finally {
            setWriting(false);
          }
        },
      },
    });
    writer.current = w;
    // Cover v6: one spokes call per knob rest, at the sentence boundary at or before the knob; kept until the letter
    // or the rest moves. Never while a pass is written, and never over a locked sentence.
    const askSpokes = (held = false) => {
      // A hold asks even while a stopped pass left the writer mid-sentence (the rest timer only runs on text changes).
      if (!spokes || writer.current !== w || (w.generating() && !held)) return;
      // Owner 12:05Z: while the fan is open the page may show a previewed spoke. A rest timer that fired then asked
      // for the preview's text: the new call replaced the pending one (its answer was dropped, so the fan sat on
      // "Finding spokes…") and the next preview was stacked on the last. An open fan keeps the call it has.
      if (fan.current?.previewing || (fan.current && w.fanOpen())) return;
      const full = w.text();
      const rest = restAt(full, w.knobOffset());
      // Nothing after the knob (it is at the letter's end): no text ahead to steer, so no call.
      if (!rest || !full.slice(rest.start, rest.end).trim() || lockedSpans(full).some((sp) => sp.end > rest.start && sp.start < rest.end)) return;
      const key = spokeKey(full, rest);
      if (fan.current?.key === key) return;
      fan.current?.ac.abort();
      const ac = new AbortController();
      fan.current = { key, rest, base: full, list: [], ac, previewing: false, state: "pending" };
      setFanReady(0);
      spokes(dialsOf(baseRef.current, []), full.slice(0, rest.start), full.slice(rest.start, rest.end), full.slice(rest.end), ac.signal).then((got) => {
        if (fan.current?.key !== key) return;
        fan.current.list = got.spokes;
        fan.current.best = got.best;
        fan.current.state = got.spokes.length ? "ready" : "empty";
        fan.current.line = got.spokes.length ? undefined : got.refused === "cap" ? PAUSED : NOTHING_NEW;
        setFanReady(got.spokes.length);
        if (got.refused === "cap") setFastSpent(true);
        w.refreshFan();
      }, () => {
        if (fan.current?.key !== key || ac.signal.aborted) return;
        fan.current.state = "empty";
        fan.current.line = "No spokes this time: try again in a moment";
        w.refreshFan();
      });
    };
    askSpokesNow.current = () => { window.clearTimeout(fanTimer.current); askSpokes(true); };
    settleRef.current = () => { window.clearTimeout(settle.current); if (check) settle.current = window.setTimeout(() => void settleCheck(), SETTLE_CHECK_MS); };
    const settleCheck = async () => {
      const text = w.text();
      if (!check || !text.trim() || text === lastChecked.current) return;
      lastChecked.current = text;
      setChecking(true);
      try {
        const { checks } = await check(text);
        if (writer.current !== w || w.text() !== text) return; // rewritten meanwhile: its own settle will check
        checks.forEach((c, i) => {
          if (unchecked(c)) return;
          if (c.supported) { claims.current.delete(i); backed.current.add(i); }
          else { claims.current.set(i, reasonOf(c.unsupported)); backed.current.delete(i); }
        });
        flag();
        setChecked(claims.current.size);
        w.mark();
      } catch { /* a spent cap or a failed check leaves the marks as they were: they read as not checked yet */ }
      finally { setChecking(false); }
    };
    checkNow.current = () => { window.clearTimeout(settle.current); lastChecked.current = ""; void settleCheck(); };
    // Started a tick late: StrictMode's mount, dispose, mount then costs no model call (and no aborted stream).
    const kick = initial ? 0 : window.setTimeout(() => w.start());
    if (initial && reveal) markSeen(filename, initial);
    if (initial) measureAxes();
    const resized = new ResizeObserver(() => measureMargin());
    resized.observe(r);
    return () => { resized.disconnect(); window.clearTimeout(marginTimer.current); window.clearTimeout(kick); window.clearTimeout(settle.current); w.dispose(); writer.current = null; for (const ac of pre.current.flying.values()) ac.abort(); };
  }, []); // eslint-disable-line react-hooks/exhaustive-deps

  // The tone spokes (CoverHandoff) moved the base dials: everything past the knob is written again, as a knob would.
  // Compared with the dials last seen, not a first-run flag: StrictMode runs this effect twice on mount.
  const lastBase = useRef(`${base.warmth},${base.technical},${base.length}`);
  useEffect(() => {
    const key = `${base.warmth},${base.technical},${base.length}`;
    if (key === lastBase.current) return;
    lastBase.current = key;
    writer.current?.invalidate();
  }, [base.warmth, base.technical, base.length]);

  const text = () => writer.current?.text() ?? initial ?? "";
  // The sentence the toolbar acts on (a pick wins over a hover), and where it sits on the page.
  const barAt = picked ?? hovered;
  const [bar, setBar] = useState<{ i: number; rects: Box[] } | null>(null);
  useLayoutEffect(() => {
    const r = root.current, el = r?.querySelector<HTMLElement>(".sp-text");
    if (barAt === null || !r || !el) { setBar(null); return; }
    const sp = sentenceSpans(el.textContent ?? "")[barAt];
    if (!sp) { setBar(null); return; }
    setBar({ i: barAt, rects: boxesOf(el, sp.start, sp.end, r) });
  }, [barAt, margin, lockCount, alt, aimed]);
  const toolLock = (i: number) => { setPicked(i); toggleLock(i); doneHint(); };
  const toolSwap = (i: number) => { setPicked(i); setAimed(null); doneHint(); cues.boxHop(xOfEl(root.current)); setSwapAsk((n) => n + 1); };
  const toolVersions = (i: number) => { setPicked(i); doneHint(); cues.boxHop(xOfEl(root.current)); void askAlts(i); };
  const lockedAt = (i: number) => locks.current.has(sentences(text())[i]?.trim() ?? "");
  // L, S and V act on the picked sentence (the knob's own L and V come first: they mark the key as handled).
  useEffect(() => {
    if (picked === null) return;
    const onKey = (e: KeyboardEvent) => {
      const t = e.target as HTMLElement | null;
      if (e.defaultPrevented || e.metaKey || e.ctrlKey || e.altKey || t?.closest?.("input, textarea, select, [contenteditable], .knob")) return;
      const k = e.key.toLowerCase();
      if (k === "l") { e.preventDefault(); toolLock(picked); }
      else if (k === "s" && aim && !lockedAt(picked)) { e.preventDefault(); toolSwap(picked); }
      else if (k === "v" && alts && !alt) { e.preventDefault(); toolVersions(picked); }
    };
    addEventListener("keydown", onKey);
    return () => removeEventListener("keydown", onKey);
  }); // eslint-disable-line react-hooks/exhaustive-deps
  const download = (name: string, body: string, type: string) => {
    const a = Object.assign(document.createElement("a"), { href: URL.createObjectURL(new Blob([body], { type })), download: name });
    a.click();
    URL.revokeObjectURL(a.href);
  };
  return (
    <section ref={frame} className={`sp${focus ? " sp-focus" : ""}`} data-gutter={gutter || undefined} data-view={plan ? "plan" : "letter"} aria-label="Cover note">
      <div className="sp-head">
        <h2 className="t-panel m-0">Cover note{(frameOf?.style === "example" || frameOf?.style === "prompt") && (
          <span className="pill match ml-2" title={frameOf.style === "example" ? "Your example letter sets the voice and structure; none of its facts are used." : "Your own instructions set the structure and style."}>In your style</span>)}{frameOf?.fast_draft && <FastDraftPill />}</h2>
        <div className="relative flex gap-1">
          {/* Cover v6: the letter is the surface; the cards, checks, facts and sentence tools are behind Plan. */}
          <button type="button" className="btn ghost t-tab" aria-label="How to use the cover note" title="How to use it"
            onClick={() => { if (plan) { setView("letter"); try { localStorage.setItem(VIEW_KEY, "letter"); } catch { /* this visit only */ } } setTour({ asked: true }); }}>?</button>
          <div role="tablist" aria-label="View" className="flex gap-1">
            {(["letter", "plan"] as const).map((v) => (
              <button key={v} type="button" role="tab" aria-selected={view === v} className={`btn t-tab${view === v ? "" : " ghost"}`}
                onClick={() => { setView(v); try { localStorage.setItem(VIEW_KEY, v); } catch { /* this visit only */ } }}>{v === "letter" ? "Letter" : "Plan"}</button>
            ))}
          </div>
          {/* final-4 N10: one primary action (Focus); the rest behind two quiet menus. */}
          {menu && <MenuButton label={menu.label} open={menuOpen} onOpen={setMenuOpen}>{menu.body}</MenuButton>}
          <MenuButton label="Export" compact disabled={empty}>
            <div className="flex flex-col items-stretch gap-1">
              <button type="button" className="btn ghost t-tab" onClick={() => { void navigator.clipboard?.writeText(toTxt(text(), frameOf)); setCopied(true); window.setTimeout(() => setCopied(false), 1500); }}>{copied ? "Copied" : "Copy"}</button>
              <button type="button" className="btn ghost t-tab" onClick={() => download(`${filename}.txt`, toTxt(text(), frameOf), "text/plain")}>Download .txt</button>
              <button type="button" className="btn ghost t-tab" onClick={() => download(`${filename}.tex`, toTex(text(), frameOf), "text/x-tex")}>Download .tex</button>
            </div>
          </MenuButton>
          <button type="button" className="btn primary t-tab" aria-pressed={focus} onClick={() => setFocus((v) => !v)}
            title={focus ? "Leave focus (Esc)" : "Full screen, dark"}>{focus ? "Leave focus" : "Focus"}</button>
        </div>
      </div>
      {toolHint && !empty && (
        <p className="sp-tip t-meta m-0" role="note">
          {plan ? <span>Point at a sentence to <b>Lock</b> it <kbd>L</kbd>, <b>Swap</b> the evidence behind it <kbd>S</kbd> or see other <b>Versions</b> <kbd>V</kbd>.</span>
            : <span>Select words or an ad phrase to rewrite · hold the circle for directions · <kbd>Esc</kbd> undoes</span>}
          <button type="button" className="icon-btn" aria-label="Dismiss the tip" title="Dismiss" onClick={() => { doneHint(); cues.reject(xOfEl(root.current)); }}>✕</button>
        </p>
      )}
      {sel && !empty && (
        <p className="sp-sel t-meta m-0" role="status" data-state={sel.state}>
          {sel.state === "streaming" && <span>Rewriting around “{clip(sel.span ?? "")}”…</span>}
          {sel.state === "done" && <span>Rewritten around “{clip(sel.span ?? "")}”. <kbd>Esc</kbd> puts it back.</span>}
          {sel.state === "refused" && <span>{sel.reason}</span>}
          {sel.state === "gap" && <><span>Your CV doesn't show “{clip(sel.requirement ?? "")}” yet. </span><GapQuestion requirement={sel.requirement ?? ""} /></>}
        </p>
      )}
      {/* The line's room is kept from the start: appearing above the letter after the first pass moved the letter
          under a writer that still had the knob's old place (a double press then landed past the menu's gate). */}
      {!empty && (
        covers ? (
          <p className="sp-covers t-meta m-0" data-testid="cover-covers" title={covers.labels.join(", ")}>
            Covers {covers.covered} of {covers.total} requirements
          </p>
        ) : <p className="sp-covers t-meta m-0" aria-hidden="true">&nbsp;</p>
      )}
      {(frameOf ?? draftFrame) && (
        <div className="sp-frame" data-testid="cover-header" data-draft={frameOf ? undefined : ""}>
          <pre>{(frameOf ?? draftFrame)!.header.join("\n")}</pre>
          <p>{(frameOf ?? draftFrame)!.salutation}</p>
        </div>
      )}
      <div ref={root} className="sp-page">
        {/* Cover v4 E4: no box around every sentence; a flagged claim has one quiet underline (the cover-unsupported
            highlight) and its reason as the text's title while the pointer is on it. */}
        <div className="sp-text" data-testid="cover-text"
          onContextMenu={(e) => { const i = sentenceAt(e.currentTarget, e.clientX, e.clientY); if (i < 0 || empty) return; e.preventDefault(); cues.boxHop(xOfEl(root.current)); setMenuAt({ x: e.clientX, y: e.clientY, i }); }}
          onClick={(e) => { if (getSelection()?.isCollapsed !== false && stepBox(e.currentTarget, e.clientX, e.clientY)) return; if (!plan) return; const i = sentenceAt(e.currentTarget, e.clientX, e.clientY); if (i >= 0) { if (i !== picked) cues.boxHop(xOfEl(root.current)); setPicked(i); setAimed(null); } }}
          onMouseUp={(e) => {
            const sel = getSelection();
            // A drag that starts or ends inside a word takes the whole word (owner 10:40: "dete|ction").
            const node = e.currentTarget.firstChild, at = sel && !sel.isCollapsed && sel.rangeCount ? offsetsIn(e.currentTarget, sel.getRangeAt(0)) : null;
            const whole = at && node ? snapToWords(node.textContent ?? "", at[0], at[1]) : null;
            const s = whole ? (node!.textContent ?? "").slice(whole.start, whole.end) : sel && !sel.isCollapsed ? sel.toString() : "";
            setSelText(s);
            // Cover v6: a drag over a few words boxes them (a small emphasis); a longer selection is for Swap.
            const n = s.trim().split(/\s+/).filter(Boolean).length;
            if (gist && n >= 1 && n <= BOX_MAX_WORDS && !emphNow.current.some((x) => x.span === s.trim())) void emphasise(s, "letter", 1);
            // Cover v7: the selection is the steer, once it settles (250 ms); a newer one cancels it.
            window.clearTimeout(selTimer.current);
            const off = select && n >= 1 && sel?.getRangeAt(0) ? offsetsIn(e.currentTarget, sel.getRangeAt(0)) : null;
            if (off) selTimer.current = window.setTimeout(() => void steerBySelection(s.trim(), "letter", off[0], off[1]), SELECT_SETTLE_MS);
          }}
          onPointerMove={(e) => hoverReason(e.currentTarget, e.clientX, e.clientY)}
          onPointerLeave={(e) => { e.currentTarget.removeAttribute("title"); leaveSoon(); }} />
        {bar && !empty && !writing && <>
          {picked !== null && bar.rects.map((b, k) => <span key={k} className="sp-picked" aria-hidden="true" style={{ transform: `translate(${Math.round(b.left)}px, ${Math.round(b.top)}px)`, width: Math.round(b.width), height: Math.round(b.height) }} />)}
          {plan && <SentenceTools at={toolsAt(bar.rects, margin?.column.left ?? 0, margin?.width ?? root.current?.clientWidth ?? 640)} locked={lockedAt(bar.i)}
            onEnter={() => window.clearTimeout(hoverOff.current)} onLeave={leaveSoon}
            onLock={() => toolLock(bar.i)} onSwap={aim ? () => toolSwap(bar.i) : undefined} onVersions={alts ? () => toolVersions(bar.i) : undefined} />}
        </>}
        {/* Cover v6: the word boxes (emphasis). The claim boxes stay off (v4 E4: one quiet underline instead). */}
        <div className="sp-boxes" aria-hidden="true" />
        {!empty && !writing && paraFlags.map((f) => {
          const sp = spansOf(text())[f.para];
          const at = sp && margin?.paras.find((p) => p.start <= sp.start && sp.start < p.end);
          if (!at) return null;
          return (
            <p key={f.para} className="sp-paraflag t-meta m-0" role="note" style={{ top: Math.round(at.bottom + 2), left: Math.round(margin!.column.left) }}>
              {f.refused ?? f.message}{" "}
              {alts && !f.refused && <button type="button" className="linkbtn t-meta" disabled={f.busy} onClick={() => void redraftFlag(f.para)}>{f.busy ? "Redrafting…" : "Redraft"}</button>}
            </p>
          );
        })}
        <div className="sp-layer" aria-hidden="false">
          <svg className="sp-links" aria-hidden="true">
            <g className="sp-hud" />
            <path className="sp-future-links" />
            <path className="sp-tuned-link" />
          </svg>
          <div className="sp-scrub" hidden aria-live="polite" />
          {/* Cover v3 C: one visible control per action, under the playhead (the writer shows the ones that apply). */}
          {margin && lean && !empty && plan && (
            <MarginHandles paras={margin.paras} column={margin.column} width={margin.width} top={axesData?.axes[0] ?? null}
              away={(i) => { const t = axesData?.axes[0]; return !!t && t.para === i && canLeanAway(t, axesData!.dead_band); }}
              ghost={ghost} ruleFor={ruleFor}
              onLean={(i, pull, preview) => { const top = axesData?.axes[0]; if (top) void leanPara(i, top.id, pull, preview); }}
              onUndo={() => void undoLean()} onClose={() => setGhost(null)} />
          )}
          <button type="button" className="knob sp-main" data-fan={fanReady || undefined}
            onKeyDown={(e) => { if (e.key === "l" || e.key === "L") { const i = sentenceAtKnob(); if (i >= 0) { e.preventDefault(); setPicked(i); toggleLock(i); } } }}
            aria-label="Drag to read the letter forward or back; arrow keys move a word, End shows it all. Dragging back discards the text past the knob and it is written again when you stop; W writes on from the knob. Hold for spokes; double click to show the key phrases; double click and hold for a future knob. Press V for other endings of this sentence, L to lock or unlock it."><span className="sp-hit" aria-hidden="true" /></button>
        </div>
        <template>
          <button className="knob future" type="button" aria-label="future knob, double click to delete"><span>…</span></button>
        </template>
        <div className="sp-cursor" aria-hidden="true" />
        {/* Cover v3 D: never a blank page with a lone knob. Used letters, or a writer that stopped, say so here. */}
        {empty && (limited || error) && (
          <div ref={keepPointer} className="sp-limit" role="alert" aria-label={limited ? "Letters used" : "The writer stopped"}>
            {limited ? <>
              <p className="t-body m-0 font-semibold">{limited.limit ? `${limited.limit} of ${limited.limit} letters used today` : "Today's letters are used"}</p>
              <p className="t-meta m-0">New letters in <Countdown /></p>
            </> : capLine(error ?? "", letters) ? (
              <p className="t-body m-0">{capLine(error ?? "", letters)}{" "}
                <Help label="the limit">Each account has a set number of letters a day and a shared budget for the month. The day resets at 00:00 UTC. Own model still works.</Help></p>
            ) : <p className="t-body m-0">{error}</p>}
            {limited && lastDraft?.trim() && (
              <div className="sp-limit-draft">
                <span className="t-eyebrow">Last draft</span>
                <p className="t-meta m-0">{lastDraft.trim()}</p>
                <button type="button" className="btn ghost t-tab self-start" onClick={() => void navigator.clipboard?.writeText(lastDraft.trim())}>Copy it</button>
              </div>
            )}
            <div className="flex flex-wrap justify-center gap-2">
              {!limited && !capLine(error ?? "", letters) && <button type="button" className="btn t-tab" onClick={() => { setError(null); writer.current?.retry(); }}>Try again</button>}
              {limited && <FastDraftActions spent={fastOut} x={() => xOfEl(root.current)} onFast={() => { fastNext.current = true; setError(null); setLimited(null); writer.current?.retry(); }} />}
              {menu && <button type="button" className={`btn t-tab${limited ? "" : " ghost"}`} onClick={() => setMenuOpen(true)}>Use own model</button>}
              {limited && onWriteSelf && <button type="button" className="btn ghost t-tab" onClick={() => { setMenuOpen(true); onWriteSelf(); }}>Write it myself</button>}
            </div>
          </div>
        )}
      </div>
      {(frameOf ?? draftFrame) && <pre className="sp-frame sp-signoff">{(frameOf ?? draftFrame)!.sign_off.join("\n")}</pre>}
      {trimmedIn === passes.current && trimmedIn > 0 && !empty && <p className="sp-trimmed t-meta m-0" role="status">Stopped before an unsupported claim</p>}
      {versions.length > 1 && !empty && (
        <nav className="sp-versions t-meta" aria-label="Versions">
          <span>Versions</span>
          {versions.map((v, i) => (
            <button key={i} type="button" className="sp-version" aria-current={v.text === shownText || undefined}
              title={[v.controls.join(", "), v.leads.length ? `led by ${v.leads.join(", ")}` : ""].filter(Boolean).join("; ") || "no steering"}
              aria-label={`Version ${i + 1} of ${versions.length}${v.controls.length ? `, ${v.controls.join(", ")}` : ""}${v.leads.length ? `, led by ${v.leads.join(", ")}` : ""}`}
              onClick={() => { writer.current?.showText(v.text, true); setShownText(v.text); }}>{i + 1}</button>
          ))}
        </nav>
      )}
      {/* QA final P1 7: a flagged claim was a red underline with no word on the page. Said here, with a way to it. */}
      {flagged.length > 0 && !empty && (
        <p className="sp-flagline t-meta m-0">
          <button type="button" className="linkbtn" title={flagged[0][1]}
            onClick={() => { cues.boxHop(xOfEl(root.current)); showSentence(flagged[0][0]); }}>{flagged.length} {flagged.length === 1 ? "claim" : "claims"} to check</button>
          {" "}not backed by your CV. The words are underlined; point at them for the reason.
        </p>
      )}
      {/* QA final P1 9: the page sound toggle went (the top bar has one); the readings are 13 px. */}
      <footer className="sp-tray">
        <output className="sp-status" aria-live="off" />
        {/* Endings and Clear dials sit in the tray, not under the playhead: there they covered pinned knobs and took
            presses meant for the knob (spaceship-parity review, final-5). */}
        <div className="sp-chips" hidden>
          <button type="button" className="sp-chip" data-chip="endings" hidden aria-label="Other endings for this sentence">Endings</button>
          <button type="button" className="sp-chip" data-chip="clear" hidden aria-label="Remove the dial knobs">Clear dials</button>
        </div>
      </footer>
      {/* final-4 N3: the readings beside the letter on a wide column, below it otherwise (index.css .cover-col). */}
      <div className="sp-aside" data-yield={gutter || undefined}>
      {axes && !empty && !plan && (
        <RequirementMap data={axesData} textEl={() => root.current?.querySelector<HTMLElement>(".sp-text") ?? null} layer={() => frame.current}
          version={`${text().length}|${margin?.width ?? 0}|${margin?.paras.length ?? 0}|${sel?.state ?? ""}`} deltas={selDeltas}
          onSteer={select ? (phrase, cover, source = "ad") => {
            // A covered theme rewrites the sentence that carries it (the server need not look for one: live 06:25, 4 s).
            const full = writer.current?.text() ?? "";
            const at = cover ? spanOfLoose(full, cover) : null;
            void steerBySelection(phrase, source, at?.[0] ?? -1, at?.[1] ?? -1);
          } : undefined} />
      )}
      {axes && !empty && plan && (
        <CoverAxes onSwap={aim ? swapPara : undefined} onEmphasise={gist ? (label) => void emphasise(label, "ad") : undefined} data={axesData} failed={axesFailed} writing={writing} onRetry={() => { setAxesFailed(false); askAxes(); }} requested={requested} deltas={deltas} busy={busy} base={base} onBase={onBase}
          onHover={(id) => setRuleFor(id === null ? null : axesData?.axes.find((a) => a.id === id)?.para ?? null)}
          onLean={(id, pull) => {
            const a = axesData?.axes.find((x) => x.id === id);
            if (!a) return;
            setRequested((r) => ({ ...r, [id]: pull }));
            if (pull === 0) return;
            void leanPara(a.para, id, pull, false);
          }} />
      )}
      {letters && letters.left > 0 && letters.left < 5 && <p className="t-meta m-0 px-4" role="status">{letters.left} {letters.left === 1 ? "letter" : "letters"} left today</p>}
      {error && !empty && (capLine(error, letters) ? (
        <p className="t-meta m-0 px-4 text-fault" role="alert">{capLine(error, letters)}{" "}
          <Help label="the limit">Each account has a set number of letters a day (a first draft or a Regenerate; rewrites past the knob do not count) and a shared budget for the month. The day resets at 00:00 UTC. Own model still works.</Help>
        </p>
      ) : <p className="t-meta m-0 px-4 text-fault" role="alert">{error}</p>)}
      {(picked !== null || (plan && lockCount > 0)) && (
        <PickPanel text={picked !== null ? sentences(text())[picked]?.trim() ?? null : null}
          locked={picked !== null && locks.current.has(sentences(text())[picked]?.trim() ?? "")} lockCount={lockCount}
          onLock={() => picked !== null && toggleLock(picked)} onClose={() => { setPicked(null); setAimed(null); }}
          onAlts={alts ? () => picked !== null && void askAlts(picked) : undefined} alt={alt} onFlip={(d) => flipAlt((alt?.k ?? -1) + d)} onEndAlt={endAlt}
          span={selText.trim()} options={aim ? evidenceOptions(axesData, facts?.facts ?? []) : []} aiming={aiming} aimed={aimed}
          onAim={(ev) => picked !== null && void runAim(picked, ev)} onUndoAim={undoAim} swapAsk={swapAsk}
          onEmphasise={gist ? () => picked !== null && void emphasise(selText.trim() || (sentences(text())[picked] ?? ""), "letter") : undefined} emphBusy={emphBusy !== null} />
      )}
      {ghost && (
        <GhostPanel ghost={ghost} onClose={() => setGhost(null)} onUndo={() => void undoLean()}
          onUse={() => { if (ghost.state === "preview" && ghost.next) void putIn(ghost.i, ghost.old, ghost.next, ghost.axis, ghost.pull); }} />
      )}
      {aimed && picked === null && (
        <section className="ov sp-aimed" aria-label="Swapped">
          <h3 className="ov-eyebrow m-0">Evidence swap</h3>
          {aimed.refused ? <p className="t-meta m-0" role="status">{aimed.refused}</p> : <>
            <p className="t-meta m-0"><del>{aimed.old.trim()}</del></p>
            <p className="t-meta m-0"><ins>{aimed.next.trim()}</ins></p>
            <button type="button" className="linkbtn t-meta self-start" onClick={undoAim}>Undo</button>
          </>}
        </section>
      )}
      {fastSpent && <p className="t-meta m-0 px-4" role="status">{PAUSED}</p>}
      {unsaved && <p className="t-meta m-0 px-4 text-fault" role="alert">Not saved: {unsaved}. The letter here is unchanged; Export keeps a copy.</p>}
      {/* Owner 10:50: a pass that stopped mid-sentence is trimmed quietly (no message; the tailor no longer sends a half sentence). */}
      {plan && (checked !== null || flagged.length > 0) && <ChecksPanel flagged={flagged} pending={pendingOf(text(), flagged, backed.current)} checking={checking}
        onCheck={check ? () => checkNow.current() : undefined} onShow={showSentence} />}
      {plan && facts && <FactsPanel facts={facts} letter={text()} onShow={showSentence} />}
      {plan && facts && aim && <CompanyBrief facts={facts.facts} canUse={picked !== null && !aiming} onUse={(i) => picked !== null && void runAim(picked, `fact:${i}`)} />}
      {plan && emph.length > 0 && (
        <EmphasisPanel list={emph} meters={emphMeters}
          onStrength={(id, s) => { setEmph((l) => l.map((e) => (e.id === id ? { ...e, strength: s, revs: 0 } : e))); cues.variantFlip(s, xOfEl(root.current)); }}
          onPin={(id) => { const on = !emph.find((e) => e.id === id)?.pinned; setEmph((l) => l.map((e) => (e.id === id ? { ...e, pinned: on, revs: 0 } : e))); (on ? cues.lock : cues.unlock)(xOfEl(root.current)); }}
          onRemove={(id) => { const k = emph.findIndex((e) => e.id === id); setEmph((l) => l.filter((e) => e.id !== id)); setEmphMeters((m) => m && k >= 0 ? m.filter((_, j) => j !== k) : m); cues.reject(xOfEl(root.current)); }} />
      )}
      </div>
      <GhostDemo root={demoRoot} ready={!empty && !writing && !plan} />
      <CoverTour root={demoRoot} open={tour !== null} focus={tour?.asked} onClose={() => setTour(null)} />
      {menuAt && (
        <SentenceMenu x={menuAt.x} y={menuAt.y} locked={lockedAt(menuAt.i)} onClose={() => setMenuAt(null)}
          onLock={() => toolLock(menuAt.i)} onSwap={aim ? () => toolSwap(menuAt.i) : undefined} onVersions={alts ? () => toolVersions(menuAt.i) : undefined}
          onEmphasise={gist ? () => void emphasise(sentences(text())[menuAt.i] ?? "", "letter") : undefined} />
      )}
    </section>
  );
}

/** A ghost button that opens one panel under it; Esc or a press outside closes it. The panel stays mounted when
 *  closed, so what it holds (a pasted letter, the spider) is still there when it opens again. */
/** A 429 from a spent day or month budget (api budget_exhausted, tailor budget): final until a new ask. */
function isCap(err: unknown) {
  // Any 429 (cover v4: four in one second at 18:21:55 were a retry on a code not listed here): asking again at once
  // only gets another.
  return err instanceof ApiRequestError && err.status === 429;
}

/** Cover v4 E3: what a spent fast share or call budget means to the owner. */
export const PAUSED = "Live rewrites paused until 00:00 · drafts still work";

/** The cap's three words, from the message the api sends ("the daily model budget is spent"), else null. */
export function capLine(message: string, letters?: Cap | null) {
  if (/letters/i.test(message) && /used/i.test(message)) return "Today's letters are used";
  // Cover v4 E3: a spent call budget while letters remain pauses the live rewrites only; never "Daily limit reached".
  if (letters && letters.left > 0 && /dai|day|fast/i.test(message) && /budget|limit|spent/i.test(message)) return PAUSED;
  if (/month/i.test(message) && /budget|limit/i.test(message)) return "Monthly limit reached";
  if (/dai|day/i.test(message) && /budget|limit/i.test(message)) return "Daily limit reached";
  return null;
}


/** Time to the next 00:00 UTC (when the day's letters reset), ticking each second. */
function Countdown() {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => { const t = window.setInterval(() => setNow(Date.now()), 1000); return () => window.clearInterval(t); }, []);
  const d = new Date(now);
  const left = Math.max(0, Date.UTC(d.getUTCFullYear(), d.getUTCMonth(), d.getUTCDate() + 1) - now);
  const s = Math.floor(left / 1000);
  const hms = [Math.floor(s / 3600), Math.floor(s / 60) % 60, s % 60].map((n) => String(n).padStart(2, "0")).join(":");
  return <time className="tabular-nums" dateTime={`PT${s}S`}>{hms}</time>;
}

function MenuButton({ label, children, compact, disabled, open: shown, onOpen }: { label: string; children: ReactNode; compact?: boolean; disabled?: boolean; open?: boolean; onOpen?(open: boolean): void }) {
  const [own, setOwn] = useState(false);
  // Controlled when the writer must open it (the limit card's "Use own model"), else its own state.
  const open = shown ?? own;
  const setOpen = (v: boolean | ((o: boolean) => boolean)) => { const next = typeof v === "function" ? v(open) : v; (onOpen ?? setOwn)(next); };
  const box = useRef<HTMLDivElement>(null);
  const id = useId();
  useEffect(() => {
    if (!open) return;
    const away = (e: PointerEvent) => { if (!box.current?.parentElement?.contains(e.target as Node)) setOpen(false); };
    // Esc closes the menu only: taken in the capture phase, so the stage's Esc (close the writer) never hears it.
    const esc = (e: KeyboardEvent) => { if (e.key === "Escape") { e.stopPropagation(); setOpen(false); } };
    addEventListener("pointerdown", away);
    addEventListener("keydown", esc, true);
    return () => { removeEventListener("pointerdown", away); removeEventListener("keydown", esc, true); };
  }, [open]);
  return (
    <>
      <button type="button" className="btn ghost t-tab" aria-expanded={open} aria-controls={id} disabled={disabled} onClick={() => setOpen((v) => !v)}>{label}</button>
      <div ref={box} id={id} className={`sp-menu${compact ? " sp-menu-compact" : ""}`} role="dialog" aria-label={label} hidden={!open}>{children}</div>
    </>
  );
}

/** Sentences with no verdict yet: neither backed nor flagged (the check has not run on them, or could not). */
export function pendingOf(text: string, flagged: [number, string][], backed: Set<number>) {
  const n = sentences(text).length;
  const flags = flagged.filter(([i]) => i < n).length;
  return Math.max(0, n - flags - [...backed].filter((i) => i < n && !flagged.some(([j]) => j === i)).length);
}

/** The claim words of a flag's reason ("Not in your CV or the ad: "x", "y"" gives "x", "y"). */
const claimWords = (why: string) => why.replace(/^Not in your CV or the ad:?\s*/, "").replace(/\.$/, "") || "this claim";

/**
 * Cover v4 B and E4: one line for the claim check. "All claims backed by your CV", or "N claims to check" with each
 * claim's words as a quiet link to its sentence (the reason on hover). Sentences the check has not reached are
 * counted apart, as not checked yet, never as failed claims.
 */
function ChecksPanel({ flagged, pending, checking, onCheck, onShow }: {
  flagged: [number, string][]; pending: number; checking: boolean; onCheck?: () => void; onShow(i: number): void;
}) {
  const n = flagged.length;
  return (
    <section className="ov sp-checks" aria-label="Checks">
      <h3 className="ov-eyebrow m-0">Checks</h3>
      <p className="t-meta m-0" role="status">
        {n === 0 ? (pending === 0 ? "All claims backed by your CV" : checking ? "Checking…" : "No claims flagged") : `${n} ${n === 1 ? "claim" : "claims"} to check`}
      </p>
      {n > 0 && (
        <ul className="m-0 flex list-none flex-col gap-1 p-0">
          {flagged.map(([i, why]) => (
            <li key={i}><button type="button" className="linkbtn t-meta" title={why} onClick={() => onShow(i)}>{claimWords(why)}</button></li>
          ))}
        </ul>
      )}
      {pending > 0 && (
        <p className="t-meta m-0">{checking ? "Checking…" : `${pending} ${pending === 1 ? "sentence" : "sentences"} not checked yet`}
          {onCheck && !checking && <>{" "}<button type="button" className="linkbtn t-meta" onClick={onCheck}>Check now</button></>}</p>
      )}
    </section>
  );
}

const STOP = new Set(["that", "with", "this", "from", "have", "their", "they", "which", "about", "into", "over", "more", "than", "your", "were", "been", "will", "also"]);
const contentWords = (s: string) => new Set((s.toLowerCase().match(/[a-z0-9][a-z0-9'-]{3,}/g) ?? []).filter((w) => !STOP.has(w)));

/** The sentence of `letter` that uses `fact` most (two content words in common at least), or -1. */
export function factSentence(fact: string, letter: string) {
  const want = contentWords(fact);
  let best = -1, most = 1;
  sentences(letter).forEach((s, i) => {
    let n = 0;
    for (const w of contentWords(s)) if (want.has(w)) n++;
    if (n > most) { most = n; best = i; }
  });
  return best;
}

/** Cover v4 B: the company facts the letter uses, each linked to its sentence; sources sit in one fold. */
function FactsPanel({ facts, letter, onShow }: { facts: { facts: CompanyFact[]; unverified: string[]; error?: string }; letter: string; onShow(i: number): void }) {
  const used = facts.facts.map((f) => ({ f, at: factSentence(f.text, letter) })).filter((x) => x.at >= 0);
  return (
    <section className="ov sp-facts" aria-label="Facts used">
      <h3 className="ov-eyebrow m-0">Facts used · <span className="tabular-nums">{used.length}</span></h3>
      {facts.error ? <p className="t-meta m-0">The web search failed, so the letter says only what the ad says about the company.</p>
        : used.length === 0 ? <p className="t-meta m-0">{facts.facts.length ? "None of the company facts made it into this letter." : "No company facts with a source, so the letter says only what the ad says."}</p>
        : (
          <ul className="m-0 flex list-none flex-col gap-1 p-0">
            {used.map(({ f, at }, i) => (
              <li key={i} className="t-meta">{f.text}{" "}
                <button type="button" className="linkbtn t-meta" onClick={() => onShow(at)} aria-label={`Show where the letter uses: ${f.text}`}>in letter</button></li>
            ))}
          </ul>
        )}
      {facts.facts.length > 0 && (
        <details className="ov-fold">
          <summary className="t-meta">Sources</summary>
          <ul className="m-0 flex list-none flex-col gap-1 p-0">
            {facts.facts.flatMap((f) => f.sources).map((src, i) => (
              <li key={i}><a className="sp-source t-meta" href={src.url} target="_blank" rel="noopener noreferrer">{src.title}</a></li>
            ))}
          </ul>
        </details>
      )}
    </section>
  );
}

/** The index of the sentence at a point in the shown text, or -1. */
function sentenceAt(el: HTMLElement, x: number, y: number): number {
  const at = offsetAt(el, x, y);
  if (at < 0) return -1;
  const spans = sentenceSpans(el.textContent ?? "");
  return spans.findIndex((sp) => at >= sp.start && at <= sp.end);
}

/** The character offset in `el`'s text under the point, or -1. */
function offsetAt(el: HTMLElement, x: number, y: number): number {
  const doc = document as Document & { caretPositionFromPoint?(x: number, y: number): { offsetNode: Node; offset: number } | null };
  const pos = doc.caretPositionFromPoint?.(x, y) ?? (() => { const r = document.caretRangeFromPoint?.(x, y); return r ? { offsetNode: r.startContainer, offset: r.startOffset } : null; })();
  if (!pos || !el.contains(pos.offsetNode)) return -1;
  const range = document.createRange();
  range.setStart(el, 0);
  range.setEnd(pos.offsetNode, pos.offset);
  return range.toString().length;
}

function readLocks(key: string): string[] {
  try { const v = JSON.parse(localStorage.getItem(key) ?? "[]"); return Array.isArray(v) ? v.map(String).slice(0, 64) : []; } catch { return []; }
}

const xOfEl = (el: Element | null) => { const r = el?.getBoundingClientRect(); return r && r.width ? r.left + r.width / 2 + scrollX : innerWidth / 2; };

/** The bar #2: what a picked span could use instead, each CV bullet the job's axes draw on, then the company facts. */
export function evidenceOptions(data: CoverAxesData | null, facts: CompanyFact[]): { ref: string; label: string; kind: "CV" | "Fact" }[] {
  const seen = new Set<string>();
  const out: { ref: string; label: string; kind: "CV" | "Fact" }[] = [];
  for (const a of data?.axes ?? []) for (const e of a.evidence) {
    if (!e.bullet_id || seen.has(e.bullet_id) || out.length >= 6) continue;
    seen.add(e.bullet_id);
    out.push({ ref: `bullet:${e.bullet_id}`, label: e.text, kind: "CV" });
  }
  facts.slice(0, 3).forEach((f, i) => out.push({ ref: `fact:${i}`, label: f.text, kind: "Fact" }));
  return out;
}

type Aimed = { at: number; old: string; next: string; refused?: string };

/** The bar #1 and #2: the picked sentence, with Lock or Unlock, and the evidence its span could use instead. */
function PickPanel({ text, locked, lockCount, onLock, onClose, span, options, aiming, aimed, onAim, onUndoAim, onAlts, alt, onFlip, onEndAlt, onEmphasise, emphBusy, swapAsk = 0 }: {
  onEmphasise?: () => void; emphBusy?: boolean; swapAsk?: number;
  text: string | null; locked: boolean; lockCount: number; onLock(): void; onClose(): void;
  onAlts?: () => void; alt: { list: string[]; k: number; busy?: boolean; refused?: string } | null; onFlip(d: number): void; onEndAlt(use: boolean): void;
  span: string; options: { ref: string; label: string; kind: "CV" | "Fact" }[]; aiming: string | null; aimed: Aimed | null; onAim(ref: string): void; onUndoAim(): void;
}) {
  const list = useRef<HTMLUListElement>(null);
  // A Swap asked before the evidence list is in (the job's axes still being read) is served when it arrives.
  const served = useRef(0);
  useEffect(() => {
    if (!swapAsk || served.current === swapAsk || !list.current) return;
    served.current = swapAsk;
    list.current.scrollIntoView?.({ block: "nearest", behavior: "smooth" });
    list.current.querySelector<HTMLButtonElement>("button:not(:disabled)")?.focus({ preventScroll: true });
  }, [swapAsk, options.length, locked]);
  return (
    <section className="ov sp-pick" aria-label="Selected sentence">
      <div className="ov-head">
        <h3 className="ov-eyebrow m-0">{text ? "Selected" : "Locked"}{lockCount > 0 && <span className="tabular-nums"> · {lockCount} locked</span>}</h3>
        {text && <button type="button" className="linkbtn t-meta" onClick={onClose} aria-label="Clear the selection">Clear</button>}
      </div>
      {text ? (
        <>
          <p className="ov-text m-0">{text}</p>
          <div className="flex flex-wrap gap-2">
            <button type="button" className="btn t-tab" aria-pressed={locked} onClick={onLock}>{locked ? "Unlock" : "Lock"}</button>
            {onAlts && !alt && <button type="button" className="btn ghost t-tab" onClick={onAlts}>Other versions of this paragraph</button>}
            {onEmphasise && <button type="button" className="btn ghost t-tab" disabled={emphBusy} aria-busy={emphBusy} onClick={onEmphasise}
              title="Later rewrites allude to this idea, in new words">{span && text.includes(span) ? "Emphasise selection" : "Emphasise"}</button>}
          </div>
          {alt && (alt.busy ? <p className="t-meta m-0" role="status">Writing three versions…</p>
            : alt.refused ? <p className="t-meta m-0" role="status">{alt.refused}</p> : (
              <div className="flex flex-wrap items-center gap-2" role="group" aria-label="Paragraph versions">
                <button type="button" className="btn ghost t-tab" aria-label="Previous version" onClick={() => onFlip(-1)}>←</button>
                <span className="t-meta tabular-nums" aria-live="polite">{alt.k < 0 ? "Original" : `Version ${alt.k + 1} of ${alt.list.length}`}</span>
                <button type="button" className="btn ghost t-tab" aria-label="Next version" onClick={() => onFlip(1)}>→</button>
                <button type="button" className="btn t-tab" onClick={() => onEndAlt(true)} disabled={alt.k < 0}>Use</button>
                <button type="button" className="btn ghost t-tab" onClick={() => onEndAlt(false)}>Keep original</button>
              </div>
            ))}
          {locked && <p className="t-meta m-0">No rewrite will change this sentence.</p>}
          {aimed && (aimed.refused ? <p className="t-meta m-0" role="status">{aimed.refused}</p> : (
            <div className="sp-aimed" role="status" aria-label="Swapped">
              <p className="t-meta m-0"><del>{aimed.old.trim()}</del></p>
              <p className="t-meta m-0"><ins>{aimed.next.trim()}</ins></p>
              <button type="button" className="linkbtn t-meta self-start" onClick={onUndoAim}>Undo</button>
            </div>
          ))}
          {!locked && options.length > 0 && (
            <div className="flex flex-col gap-1">
              <p className="t-meta m-0">{span && text.includes(span) ? <>Use instead for “{span}”:</> : "Use instead:"}</p>
              {/* QA final P1 6: option rows with a marker, not a wall of underlined links. */}
              <ul ref={list} className="sp-opts m-0 list-none p-0" aria-label="Evidence to use instead">
                {options.map((o) => (
                  <li key={o.ref}><button type="button" className="sp-opt" disabled={aiming !== null} aria-busy={aiming === o.ref}
                    onClick={() => onAim(o.ref)}><span className="sp-opt-mark" aria-hidden="true" /><span className="sp-opt-kind">{o.kind === "CV" ? "CV line" : "Company fact"}</span><span className="sp-opt-text">{o.label}</span></button></li>
                ))}
              </ul>
            </div>
          )}
        </>
      ) : <p className="t-meta m-0">Rewrites keep locked sentences word for word. Click a sentence to pick it.</p>}
    </section>
  );
}

/**
 * The bar #1 in a paragraph rewrite: each locked sentence of `old` stands, word for word, at its own place in `next`
 * (the sentence the rewrite put there gives way to it). Unlocked sentences are the rewrite's.
 */
export function keepLocked(old: string, next: string, locked: Set<string>): string {
  const was = sentences(old).map((s) => s.trim());
  const pinned = was.map((s, k) => [k, s] as const).filter(([, s]) => locked.has(s));
  if (!pinned.length) return next;
  const out = sentences(next).map((s) => s.trim()).filter((s) => !locked.has(s));
  // Sentence for sentence where the rewrite kept the count (its version of the locked one gives way); inserted where
  // it wrote fewer.
  const replace = out.length >= was.length;
  for (const [k, s] of pinned) {
    if (replace) out[k] = s;
    else out.splice(Math.min(k, out.length), 0, s);
  }
  return out.join(" ");
}

/**
 * Cover v4 D3: one sentence's grounding, in plain words: its flag (the claim check found no support), else the CV line
 * it draws on and the requirement it answers, else the company fact it uses and where that came from, else that no CV
 * line was found near it.
 */
export function groundOf(i: number, flagged: [number, string][], g: { bullet: string | null; req?: string } | undefined, facts: CompanyFact[], sentence: string): string | null {
  const flag = flagged.find(([j]) => j === i)?.[1];
  if (flag) return flag;
  const fact = facts.find((f) => factSentence(f.text, sentence) === 0);
  const parts: string[] = [];
  if (g?.bullet) parts.push(`From your CV: ${g.bullet}`);
  if (g?.req) parts.push(`Answers: ${g.req}`);
  if (fact) parts.push(`Company fact: ${fact.text} (${fact.sources.map((s) => s.title).join(", ")})`);
  if (parts.length) return parts.join("\n");
  return g ? "No CV line found close to this sentence." : null;
}

/**
 * Live 2026-12-04: a paragraph version came back with the prompt's JSON tail (`", "after": "\n\nSpeechmatics…`) and,
 * once used, put the next paragraph into this one. Text from the model that carries JSON keys or escapes, or the start
 * of the text after the span, never goes into the letter.
 */
export function echoesPrompt(t: string, after: string): boolean {
  if (/"(before|after|paragraph|span|from)"\s*:|\\n|^\s*[{[]|[}\]]\s*$/.test(t)) return true;
  const head = after.replace(/\s+/g, " ").trim().slice(0, 40);
  return head.length >= 20 && t.replace(/\s+/g, " ").includes(head);
}

/** First visit: the one-line tip naming the sentence tools is shown until dismissed or a tool is used. */
const HINT_KEY = "wl.cover.hint.tools";
const VIEW_KEY = COVER_VIEW_KEY;

type Box = { left: number; top: number; width: number; height: number };

/** The line boxes of `el`'s text [start, end), relative to `page` (jsdom has no layout: none). */
function boxesOf(el: HTMLElement, start: number, end: number, page: HTMLElement): Box[] {
  const walk = document.createTreeWalker(el, NodeFilter.SHOW_TEXT);
  const range = document.createRange();
  let at = 0, began = false;
  for (let n = walk.nextNode(); n; n = walk.nextNode()) {
    const len = n.textContent?.length ?? 0;
    if (!began && start <= at + len) { range.setStart(n, start - at); began = true; }
    if (began && end <= at + len) { range.setEnd(n, end - at); break; }
    at += len;
  }
  if (!began || typeof range.getClientRects !== "function") return [];
  const base = page.getBoundingClientRect();
  return [...range.getClientRects()].filter((b) => b.width > 0)
    .map((b) => ({ left: b.left - base.left, top: b.top - base.top, width: b.width, height: b.height }));
}

/** Where the tools go: in the left gutter beside the sentence's first line when it is wide enough (nothing there to
 *  cover: the lean handles use the right one), else under its last line. */
export function toolsAt(rects: Box[], columnLeft: number, width: number): { x: number; y: number; side: "gutter" | "below" } {
  const first = rects[0], last = rects.at(-1);
  if (!first || !last) return { x: 0, y: 0, side: "below" };
  if (columnLeft >= TOOLS_W + 16) return { x: columnLeft - TOOLS_W - 12, y: first.top, side: "gutter" };
  return { x: Math.max(0, Math.min(last.left, width - 300)), y: last.top + last.height + 4, side: "below" };
}
const TOOLS_W = 108;

/** Lock, Swap evidence and Versions for one sentence, each with its key. */
function SentenceTools({ at, locked, onLock, onSwap, onVersions, onEnter, onLeave }: {
  at: { x: number; y: number; side: "gutter" | "below" }; locked: boolean;
  onLock(): void; onSwap?: () => void; onVersions?: () => void; onEnter(): void; onLeave(): void;
}) {
  return (
    <div ref={keepPointer} className="sp-tools" role="toolbar" aria-label="Sentence tools" data-side={at.side}
      style={{ transform: `translate(${Math.round(at.x)}px, ${Math.round(at.y)}px)` }} onPointerEnter={onEnter} onPointerLeave={onLeave}>
      <button type="button" aria-pressed={locked} onClick={onLock} aria-label={`${locked ? "Unlock" : "Lock"} (L)`} title={locked ? "Unlock: rewrites may change it again (L)" : "Lock: no rewrite changes this sentence (L)"}>{locked ? "Unlock" : "Lock"} <kbd aria-hidden="true">L</kbd></button>
      {onSwap && <button type="button" disabled={locked} onClick={onSwap} aria-label="Swap evidence (S)" title={locked ? "Unlock it to swap its evidence" : "Swap evidence: rewrite it with another CV line or company fact (S)"}>Swap <kbd aria-hidden="true">S</kbd></button>}
      {onVersions && <button type="button" onClick={onVersions} aria-label="Versions (V)" title="Three other versions of its paragraph (V)">Versions <kbd aria-hidden="true">V</kbd></button>}
    </div>
  );
}
