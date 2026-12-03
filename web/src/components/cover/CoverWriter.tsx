import { useEffect, useReducer, useRef, useState, type ReactNode } from "react";
import { Panel } from "../shell/Panel";
import {
  coverReducer, finishedCount, initialCover, sentences, toTex, toTxt, type CoverEvent, type CoverState, type Dials,
} from "../../lib/cover";

const DIAL_LABELS: { key: keyof Dials; label: string; lo: string; hi: string }[] = [
  { key: "warmth", label: "Warmth", lo: "Formal", hi: "Warm" },
  { key: "technical", label: "Technical", lo: "Plain", hi: "Detailed" },
  { key: "length", label: "Length", lo: "Short", hi: "Long" },
];

export interface SentenceProps {
  index: number; text: string; reason?: string;
  /** JR-68b: the CV bullet this sentence draws on, null when none is close enough, absent until looked up. */
  drawsOn?: string | null;
}

/**
 * Cover note writer. `source` is the current SSE stream (token, cancel, claim, done); when the dials
 * change the component calls `onRestart(n, dials)` with the number of finished sentences, and the parent
 * hands back a new `source` that continues from sentence n. `renderText` lets lane ui wrap the text
 * with its word-landing animation without touching this file.
 */
export function CoverWriter({ source, dials, onDials, onRestart, renderText, filename = "cover-note" }: {
  source: AsyncIterable<CoverEvent> | null;
  dials: Dials;
  onDials(d: Dials): void;
  onRestart(fromSentence: number, dials: Dials): void;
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
    if (DIAL_LABELS.every((d) => next[d.key] === streamed.current[d.key])) return;
    streamed.current = next;
    // Text already shown stays; the writer continues after the last finished sentence.
    const n = finishedCount(stateRef.current);
    dispatch({ type: "cancel", from: n });
    onRestart(n, next);
  }

  const parts: SentenceProps[] = sentences(state.text).map((text, index) => ({ index, text, reason: state.unsupported[index], drawsOn: state.draws?.[index]?.bullet }));
  const flagged = parts.filter((p) => p.reason);
  // Each CV bullet the note draws on, once, with the sentences that use it, in the order they first appear.
  const drawn = new Map<string, number[]>();
  for (const p of parts) if (p.drawsOn) drawn.set(p.drawsOn, [...(drawn.get(p.drawsOn) ?? []), p.index + 1]);
  const unbacked = parts.filter((p) => p.drawsOn === null).map((p) => p.index + 1);
  const plain = (
    <p className="t-body" data-testid="cover-text">
      {parts.map((p) => p.reason
        ? <u key={p.index} className="cover-unsupported" title={p.reason} style={{ textDecorationColor: "var(--fault-text)", textDecorationStyle: "wavy" }}>{p.text}</u>
        : <span key={p.index} title={p.drawsOn ? `Draws on: ${p.drawsOn}` : undefined}>{p.text}</span>)}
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
        <button type="button" className="btn" disabled={empty} onClick={() => void copy()}>{copied ? "Copied" : "Copy"}</button>
        <button type="button" className="btn" disabled={empty} onClick={() => download("txt")}>Download .txt</button>
        <button type="button" className="btn" disabled={empty} onClick={() => download("tex")}>Download .tex</button>
      </>
    }>
      <div className="flex flex-col gap-3" style={{ padding: "var(--pad)" }}>
        <fieldset className="flex gap-4">
          <legend className="t-label">Dials</legend>
          {DIAL_LABELS.map((d) => (
            <label key={d.key} className="t-label flex flex-1 flex-col">
              {d.label}
              <input type="range" min={0} max={1} step={0.05} value={dials[d.key]}
                aria-valuetext={`${Math.round(dials[d.key] * 100)} percent, from ${d.lo} to ${d.hi}`}
                onChange={(e) => onDials({ ...dials, [d.key]: Number(e.target.value) })}
                onPointerUp={(e) => commit({ ...dials, [d.key]: Number(e.currentTarget.value) })}
                onKeyUp={(e) => { if (e.key.startsWith("Arrow") || e.key === "Home" || e.key === "End" || e.key.startsWith("Page")) commit({ ...dials, [d.key]: Number(e.currentTarget.value) }); }} />
              <span className="t-meta">{d.lo} to {d.hi}</span>
            </label>
          ))}
        </fieldset>
        <div aria-live="off">
          {empty ? <p className="t-meta">{source && !error ? "Writing…" : "No note yet."}</p> : renderText ? renderText(parts, state) : plain}
        </div>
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
