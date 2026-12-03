import { useEffect, useLayoutEffect, useReducer, useRef, useState, type ReactNode } from "react";
import { pinsOf, placeInRightMargin, type Pin } from "../../lib/pins";
import { FocusRail } from "./FocusRail";
import { Panel } from "../shell/Panel";
import {
  coverReducer, finishedCount, initialCover, samePrompt, sentences, toTex, toTxt, type CoverEvent, type CoverState, type Dials,
} from "../../lib/cover";

const SCRUBBED = { opacity: 0.4, textDecoration: "line-through" } as const;
const DIAL_LABELS: { key: keyof Dials; label: string; lo: string; hi: string }[] = [
  { key: "warmth", label: "Warmth", lo: "Formal", hi: "Warm" },
  { key: "technical", label: "Technical", lo: "Plain", hi: "Detailed" },
  { key: "length", label: "Length", lo: "Short", hi: "Long" },
];

export interface SentenceProps {
  index: number; text: string; reason?: string;
  /** JR-68b: the CV bullet this sentence draws on, null when none is close enough, absent until looked up. */
  drawsOn?: string | null;
  /** JR-68a: past the timeline handle, so it will be rewritten on release. */
  scrubbed?: boolean;
}

/**
 * Cover note writer. `source` is the current SSE stream (token, cancel, claim, done); when the dials
 * change the component calls `onRestart(n, dials)` with the number of finished sentences, and the parent
 * hands back a new `source` that continues from sentence n. `renderText` lets lane ui wrap the text
 * with its word-landing animation without touching this file.
 */
export function CoverWriter({ source, dials, onDials, onRestart, onPin, renderText, filename = "cover-note" }: {
  source: AsyncIterable<CoverEvent> | null;
  dials: Dials;
  onDials(d: Dials): void;
  onRestart(fromSentence: number, dials: Dials): void;
  /** JR-68a: the sentence the timeline is pinned at (null = the end), so a steer elsewhere rewrites from there too. */
  onPin?(from: number | null): void;
  renderText?(sentences: SentenceProps[], state: CoverState): ReactNode;
  filename?: string;
}) {
  const [state, dispatch] = useReducer(coverReducer, initialCover);
  const [error, setError] = useState<string | null>(null);
  const [copied, setCopied] = useState(false);
  const stateRef = useRef(state);
  stateRef.current = state;

  // The dials the open stream was written with: a release that lands back on them changes nothing, and
  // reopening would cost a model call.
  const streamed = useRef<Dials>(dials);
  // JR-68a timeline. `pin` is where the last release left the handle (null = the end of the note); `drag` is
  // the handle while it moves, which only dims text: nothing is sent until release.
  const [pin, setPin] = useState<number | null>(null);
  const [drag, setDrag] = useState<number | null>(null);
  useEffect(() => {
    if (!source) return;
    let live = true;
    setError(null);
    // One iterator per effect run, returned on cleanup, so StrictMode's second run gets a fresh stream
    // rather than a finished one (a source may hand out a new iterator each time it is asked).
    const it = source[Symbol.asyncIterator]();
    (async () => {
      try { for (;;) { const r = await it.next(); if (!live || r.done) return; dispatch(r.value); } }
      catch (err) { if (live) setError(err instanceof Error ? err.message : "The stream stopped"); }
    })();
    return () => { live = false; void it.return?.(undefined)?.catch(() => {}); };
  }, [source]);

  function commit(next: Dials) {
    onDials(next);
    // Same prompt bands as the open stream: the model would write the same note, so nothing is reopened.
    if (samePrompt(next, streamed.current)) return;
    streamed.current = next;
    // Text already shown stays up to the timeline's pin, or else the last finished sentence; the writer
    // continues from there.
    const n = Math.min(pin ?? Infinity, finishedCount(stateRef.current));
    dispatch({ type: "cancel", from: n });
    onRestart(n, next);
  }

  function release(value: number) {
    setDrag(null);
    const total = finishedCount(stateRef.current);
    const next = value >= total ? null : value;
    // Same place, same dials: nothing to rewrite, so no model call.
    if (next === pin) return;
    setPin(next);
    onPin?.(next);
    if (next === null) return;
    // Sentences before the handle are sent back verbatim; everything from it on is rewritten. Opening the new
    // stream aborts the one in flight.
    streamed.current = dials;
    dispatch({ type: "cancel", from: next });
    onRestart(next, dials);
  }

  const total = finishedCount(state);
  const handle = Math.min(drag ?? pin ?? total, total);
  const parts: SentenceProps[] = sentences(state.text).map((text, index) => ({ index, text, reason: state.unsupported[index], drawsOn: state.draws?.[index]?.bullet, scrubbed: drag !== null && index >= drag }));
  const flagged = parts.filter((p) => p.reason);
  // Each CV bullet the note draws on, once, with the sentences that use it, in the order they first appear.
  const drawn = new Map<string, number[]>();
  for (const p of parts) if (p.drawsOn) drawn.set(p.drawsOn, [...(drawn.get(p.drawsOn) ?? []), p.index + 1]);
  const unbacked = parts.filter((p) => p.drawsOn === null).map((p) => p.index + 1);
  const plain = (
    <p className="t-body" data-testid="cover-text">
      {parts.map((p) => p.reason
        ? <u key={p.index} data-sentence={p.index} className="cover-unsupported" title={p.reason} style={{ textDecorationColor: "var(--fault-text)", textDecorationStyle: "wavy" }}>{p.text}</u>
        : <span key={p.index} data-sentence={p.index} title={p.drawsOn ? `Draws on: ${p.drawsOn}` : undefined} style={p.scrubbed ? SCRUBBED : undefined}>{p.text}</span>)}
    </p>
  );

  async function copy() {
    await navigator.clipboard?.writeText(toTxt(state.text));
    setCopied(true);
  }
  function download(kind: "txt" | "tex") {
    const body = kind === "txt" ? toTxt(state.text) : toTex(state.text);
    const url = URL.createObjectURL(new Blob([body], { type: "text/plain" }));
    const a = document.createElement("a");
    a.href = url; a.download = `${filename}.${kind}`; a.click();
    URL.revokeObjectURL(url);
  }

  const empty = !state.text;
  return (
    <Panel title="Cover note" actions={
      <>
        <button type="button" className="btn ghost t-tab" disabled={empty} onClick={() => void copy()}>{copied ? "Copied" : "Copy"}</button>
        <button type="button" className="btn ghost t-tab" disabled={empty} onClick={() => download("txt")}>Download .txt</button>
        <button type="button" className="btn ghost t-tab" disabled={empty} onClick={() => download("tex")}>Download .tex</button>
      </>
    }>
      <div className="flex flex-col gap-3" style={{ padding: "var(--pad)" }}>
        {/* Drawn like the shared Dial (impeccable #10): label, track, the two ends under it. The legend is for screen readers. */}
        <fieldset className="m-0 flex flex-wrap gap-x-6 gap-y-3 border-0 p-0">
          <legend className="sr-only">Tone dials</legend>
          {DIAL_LABELS.map((d) => (
            <label key={d.key} className="dial min-w-[160px] flex-1">
              <span className="t-label">{d.label}</span>
              <input type="range" className="range-dial" style={{ "--fill": `${dials[d.key] * 100}%` } as React.CSSProperties} min={0} max={1} step={0.05} value={dials[d.key]}
                aria-valuetext={`${Math.round(dials[d.key] * 100)} percent, from ${d.lo} to ${d.hi}`}
                onChange={(e) => onDials({ ...dials, [d.key]: Number(e.target.value) })}
                onPointerUp={(e) => commit({ ...dials, [d.key]: Number(e.currentTarget.value) })}
                onKeyUp={(e) => { if (e.key.startsWith("Arrow") || e.key === "Home" || e.key === "End" || e.key.startsWith("Page")) commit({ ...dials, [d.key]: Number(e.currentTarget.value) }); }} />
              <span className="t-meta flex justify-between" aria-hidden="true"><span>{d.lo}</span><span>{d.hi}</span></span>
            </label>
          ))}
        </fieldset>
        {total > 0 && (
          <label className="dial">
            <span className="t-label">Rewrite from sentence</span>
            <input type="range" className="range-dial" style={{ "--fill": `${(handle / total) * 100}%` } as React.CSSProperties} min={0} max={total} step={1} value={handle} aria-label="Rewrite from sentence"
              aria-valuetext={handle >= total ? `End of the note, ${total} sentences kept` : `Sentence ${handle + 1} of ${total}: keeps ${handle}, rewrites the rest`}
              onChange={(e) => setDrag(Number(e.target.value))}
              onPointerUp={(e) => release(Number(e.currentTarget.value))}
              onKeyUp={(e) => { if (e.key.startsWith("Arrow") || e.key === "Home" || e.key === "End" || e.key.startsWith("Page")) release(Number(e.currentTarget.value)); }} />
            <span className="t-meta">{drag !== null && drag < total ? `Release to keep ${drag} sentence${drag === 1 ? "" : "s"} and rewrite from sentence ${drag + 1}` : pin !== null ? `Pinned at sentence ${pin + 1}: a dial change rewrites from here` : "Drag back to rewrite the note from a sentence"}</span>
          </label>
        )}
        {empty ? <p className="t-meta" aria-live="off">{source && !error ? "Writing…" : "No note yet."}</p> : (
          <RequirementPins pins={pinsOf(state, drag)} textKey={total} draws={state.draws} requirements={state.requirements ?? []}>
            <div aria-live="off">{renderText ? renderText(parts, state) : plain}</div>
          </RequirementPins>
        )}
        {/* A failure is said once, in the alert below; the status line just stops saying "Writing…". */}
        <p className="t-meta" role="status">{error ? "" : state.done ? "Done" : source ? "Writing…" : ""}</p>
        {(drawn.size > 0 || unbacked.length > 0) && (
          <section aria-label="Draws on your CV">
            <h3 className="t-label">Draws on your CV</h3>
            <ul className="m-0 list-none p-0">
              {[...drawn].map(([bullet, at]) => (
                <li key={bullet} className="t-meta stream"><span className="land"><span className="t-data">{at.length === 1 ? "Sentence" : "Sentences"} {at.join(", ")}</span> draws on: <span className="text-ink">{bullet}</span></span></li>
              ))}
            </ul>
            {unbacked.length > 0 && (
              <p className="pill warn t-meta m-0 mt-1">{unbacked.length === 1 ? "Sentence" : "Sentences"} {unbacked.join(", ")}: no CV bullet behind {unbacked.length === 1 ? "it" : "them"}. Fine for a greeting or sign-off; check any claim.</p>
            )}
          </section>
        )}
        {flagged.length > 0 && (
          <div>
            <h3 className="t-label">Unsupported sentences</h3>
            <ul>{flagged.map((p) => <li key={p.index} className="t-meta">Sentence {p.index + 1}: {p.reason}</li>)}</ul>
          </div>
        )}
        {error && <p role="alert" className="pill fault t-meta">{error}</p>}
      </div>
    </Panel>
  );
}

const PIN_SAYS: Record<Pin["state"], (n: number) => string> = {
  open: () => "not addressed yet",
  pending: (n) => `sentence ${n}, being checked`,
  met: (n) => `sentence ${n}, checked against your CV`,
  unsupported: (n) => `sentence ${n}, the check could not find it in your CV`,
};

/**
 * Spaceship S2: the job's requirements as chips. A chip flies to the right margin, level with the first sentence that
 * addresses it (bge score from the draws events), and goes solid only when that sentence's claim check passes;
 * unsupported it stays dashed. Scrubbing the timeline back before the sentence unpins it. Placement runs when a pin
 * or the text changes, never per frame; pins move with a CSS transform transition.
 */
function RequirementPins({ pins, textKey, draws, requirements, children }: {
  pins: Pin[]; textKey: number; draws: CoverState["draws"]; requirements: string[]; children: ReactNode;
}) {
  const sheet = useRef<HTMLDivElement>(null);
  const wrap = useRef<HTMLElement>(null);
  const hasRail = Object.values(draws ?? {}).some((d) => d.near?.length || d.reqs?.length);
  const [tops, setTops] = useState<Record<number, number>>({});
  const pinned = pins.filter((p) => p.sentence !== undefined);
  const key = pinned.map((p) => `${p.req}@${p.sentence}:${p.state}`).join(",");
  useLayoutEffect(() => {
    const el = sheet.current;
    if (!el || !pinned.length) return;
    const anchors = pinned.map((p) => (el.querySelector<HTMLElement>(`[data-sentence="${p.sentence}"]`)?.offsetTop ?? 0));
    const heights = pinned.map((p) => el.querySelector<HTMLElement>(`[data-pin="${p.req}"]`)?.offsetHeight ?? 24);
    const placed = placeInRightMargin(pinned.map((_, i) => ({ anchor: anchors[i], height: heights[i] })));
    const next: Record<number, number> = {};
    pinned.forEach((p, i) => { next[p.req] = placed[i]; });
    setTops((t) => (pinned.every((p) => t[p.req] === next[p.req]) && Object.keys(t).length === pinned.length ? t : next));
  }, [key, textKey]); // eslint-disable-line react-hooks/exhaustive-deps
  const met = pins.filter((p) => p.state === "met").length;
  const chip = (p: Pin) => (
    <li key={p.req} data-pin={p.req} data-state={p.state} className={`req-pin t-meta is-${p.state}`}
      aria-label={`${p.text}: ${PIN_SAYS[p.state](p.sentence !== undefined ? p.sentence + 1 : 0)}`}
      style={p.sentence !== undefined && tops[p.req] !== undefined ? { transform: `translateY(${tops[p.req]}px)` } : undefined}>
      <span className="req-pin-text">{p.text}</span>
    </li>
  );
  return (
    // One tree shape whether or not requirements have arrived: swapping it would remount the note and replay its
    // word landing.
    <section ref={wrap} aria-label={pins.length ? "Requirements this note covers" : undefined} className="req-sheet-wrap">
      {pins.length > 0 && (
        <>
          <div className="flex items-baseline justify-between gap-2">
            <span className="t-label">Requirements</span>
            <span className="t-meta" aria-live="polite">Covers {met} of {pins.length}</span>
          </div>
          <ul className="req-open m-0 flex list-none flex-wrap gap-1 p-0">{pins.filter((p) => p.sentence === undefined).map(chip)}</ul>
        </>
      )}
      <div ref={sheet} className="req-sheet">
        {children}
        <ul className="req-margin m-0 list-none p-0">{pinned.map(chip)}</ul>
      </div>
      {hasRail && <FocusRail area={wrap} draws={draws} requirements={requirements} />}
    </section>
  );
}
