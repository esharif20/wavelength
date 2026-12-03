import { useEffect, useRef, useState } from "react";
import { DEFAULT_DIALS, finishedCount, initialCover, type CoverEvent, type Dials } from "../../lib/cover";
import { sameDials, toneDials } from "../cover/handoff";
import { CoverWriter, type SentenceProps } from "../cover/CoverWriter";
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

  return (
    <div className="mx-auto flex w-full max-w-[880px] flex-col gap-4">
      {sample && <SampleNote>Sample note, no model</SampleNote>}
      {!source ? (
        <div className="tailor-bar flex flex-wrap items-center gap-3">
          <p className="t-meta m-0 flex-1">A short note for {title}, written from your CV and the ad. Every sentence is checked against both.</p>
          <button type="button" className="btn primary t-tab" onClick={() => open(0, dials)}>Write a cover note</button>
        </div>
      ) : (
        <CoverWriter source={source} dials={dials} onDials={setDials} filename={`cover-${eventId}`}
          onRestart={(n, d) => open(n, d)} onPin={(k) => { pin.current = k; }}
          renderText={(parts: SentenceProps[], state) => {
            shown.current = state.text;
            return (
              <p className="t-body m-0" data-testid="cover-text">
                {parts.map((p) => {
                  const body = <StreamText text={p.text} landOnMount={p.index >= settled.current} className="whitespace-pre-wrap" />;
                  return p.reason
                    ? <u key={p.index} className="cover-unsupported" title={p.reason} style={{ textDecorationColor: "var(--fault-text)", textDecorationStyle: "wavy" }}>{body}</u>
                    : <span key={p.index} style={p.scrubbed ? { opacity: 0.4, textDecoration: "line-through" } : undefined}>{body}</span>;
                })}
              </p>
            );
          }} />
      )}
      {job && <CoverHandoff api={api} eventId={eventId} job={job} onRelease={(w) => {
        // Only the tone spokes move the writer's dials; a release that lands on the same dials costs nothing.
        const next = toneDials(w);
        if (sameDials(next, dials)) return;
        setDials(next);
        if (source) open(Math.min(pin.current ?? Infinity, finishedCount({ ...initialCover, text: shown.current })), next);
      }} />}
    </div>
  );
}
