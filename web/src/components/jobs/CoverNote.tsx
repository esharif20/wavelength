import { useEffect, useRef, useState } from "react";
import { DEFAULT_DIALS, finishedCount, initialCover, samePrompt, savedEvents, type CoverEvent, type Dials } from "../../lib/cover";
import { sameDials, toneDials } from "../cover/handoff";
import { sentenceClass, CoverWriter, type SentenceProps } from "../cover/CoverWriter";
import { StreamText } from "../stream";
import { SampleNote } from "../shell/Panel";
import { useJobs } from "./JobRadar";
import { CoverHandoff } from "../cover/CoverHandoff";
import type { JobEvent } from "../../lib/jobtypes";

/**
 * The cover note for a kept job: ui2's CoverWriter, fed by GET /cover/{id}/stream (JR-24). A dial change
 * aborts the open stream and reopens from the sentences already shown; words land as they stream.
 */
export function CoverNote({ eventId, title, job }: { eventId: string; title: string; job?: JobEvent }) {
  const { api, sample } = useJobs();
  const [dials, setDials] = useState<Dials>(DEFAULT_DIALS);
  const [source, setSource] = useState<AsyncIterable<CoverEvent> | null>(null);
  const abort = useRef<AbortController | null>(null);
  const shown = useRef("");
  // Sentences on screen when a pass opens keep still; only ones written after it land.
  const settled = useRef(0);
  // JR-68a: where the writer's timeline is pinned (null = the end); a tone release rewrites from there.
  const pin = useRef<number | null>(null);

  const open = (from: number, d: Dials) => {
    abort.current?.abort();
    setSavedAt(null);
    settled.current = from;
    const text = shown.current;
    // Each iteration opens its own request and returning the iterator aborts it, so StrictMode's double
    // effect gets a fresh stream instead of a used-up generator.
    setSource({
      [Symbol.asyncIterator]() {
        abort.current?.abort();
        const c = new AbortController();
        abort.current = c;
        const it = api.cover(eventId, d, text, from, c.signal)[Symbol.asyncIterator]();
        return {
          next: () => it.next(),
          return: async (v?: unknown) => { c.abort(); void it.return?.(v as never)?.catch(() => {}); return { done: true as const, value: v as never }; },
        };
      },
    });
  };
  useEffect(() => () => abort.current?.abort(), []);
  // e2e-live #10: the api saves each finished note on the tailoring; reopening the tab shows it again
  // (replayed locally: no request, no model call) instead of offering to write it from scratch.
  const [savedAt, setSavedAt] = useState<string | null>(null);
  useEffect(() => {
    let live = true;
    api.tailoring(eventId).then((t) => {
      const saved = t.cover;
      if (!live || !saved?.text) return;
      setSource((cur) => {
        if (cur) return cur; // the owner already started writing
        const evs = savedEvents(saved);
        shown.current = saved.text;
        settled.current = Infinity; // nothing "lands": it was written before
        setDials(saved.dials);
        setSavedAt(saved.created_at);
        return { async *[Symbol.asyncIterator]() { yield* evs; } };
      });
    }).catch(() => { /* no tailoring yet, or offline: the Write button stays */ });
    return () => { live = false; };
  }, [api, eventId]);

  return (
    <div className="mx-auto flex w-full max-w-[880px] flex-col gap-4">
      {sample && <SampleNote>Sample note, no model</SampleNote>}
      {savedAt && <p className="t-meta m-0">Saved {new Date(savedAt).toLocaleString(undefined, { dateStyle: "medium", timeStyle: "short" })}. Move a dial or drag back to rewrite it.</p>}
      {!source ? (
        <div className="tailor-bar flex flex-wrap items-center gap-3">
          <p className="t-meta m-0 flex-1">A short note for {title}, written from your CV and the ad. Every sentence is checked against both.</p>
          <button type="button" className="btn primary t-tab" onClick={() => open(0, dials)}>Write a cover note</button>
        </div>
      ) : (
        <CoverWriter source={source} dials={dials} onDials={setDials} filename={`cover-${eventId}`}
          noteId={eventId} onEdit={(d, e, signal) => api.coverEdit(eventId, d, e, signal)}
          onRestart={(n, d) => open(n, d)} onPin={(k) => { pin.current = k; }}
          renderText={(parts: SentenceProps[], state) => {
            shown.current = state.text;
            // e2e-live #20: a title tooltip is invisible on touch and easy to miss, so say what the check
            // couldn't find under the note, sentence by sentence.
            const flagged = parts.filter((p) => p.reason && !p.scrubbed);
            return (
              <>
              <p className="t-body m-0" data-testid="cover-text">
                {parts.map((p) => {
                  const body = <StreamText text={p.text} landOnMount={p.index >= settled.current} className="whitespace-pre-wrap" />;
                  return p.reason
                    ? <u key={p.index} data-sentence={p.index} className={`cover-unsupported ${sentenceClass(p) ?? ""}`} title={p.reason}>{body}</u>
                    : <span key={p.index} data-sentence={p.index} className={sentenceClass(p)} style={p.scrubbed ? { opacity: 0.4, textDecoration: "line-through" } : undefined}>{body}</span>;
                })}
              </p>
              {flagged.length > 0 && (
                <ul className="m-0 mt-2 flex list-none flex-col gap-1 p-0" aria-label="Claims the check couldn't find">
                  {flagged.map((p) => <li key={p.index} className="t-meta"><span className="text-fault">Sentence {p.index + 1}:</span> {p.reason}</li>)}
                </ul>
              )}
              </>
            );
          }} />
      )}
      {job && <CoverHandoff api={api} eventId={eventId} job={job} onRelease={(w) => {
        // Only the tone spokes move the writer's dials; a release that lands on the same dials costs nothing.
        const next = toneDials(w);
        if (sameDials(next, dials)) return;
        setDials(next);
        // Inside the same prompt bands the note would come back the same: show the dials, spend nothing.
        if (samePrompt(next, dials)) return;
        if (source) open(Math.min(pin.current ?? Infinity, finishedCount({ ...initialCover, text: shown.current })), next);
      }} />}
    </div>
  );
}
