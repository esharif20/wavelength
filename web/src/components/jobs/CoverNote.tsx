import { letterOf } from "../../lib/coverstream";
import { useEffect, useState } from "react";
import { DEFAULT_DIALS, samePrompt, sentences, type Dials } from "../../lib/cover";
import { sameDials, toneDials } from "../cover/handoff";
import { SpaceshipWriter } from "../cover/SpaceshipWriter";
import { SampleNote } from "../shell/Panel";
import { useJobs } from "./JobRadar";
import { CoverHandoff } from "../cover/CoverHandoff";
import type { CoverLetterFrame, JobEvent } from "../../lib/jobtypes";

/**
 * The cover note for a kept job: Cover v2's Spaceship writer, fed by POST /cover/{id}/stream (JR-24) with the
 * text before its knob as the prefix: every pass continues the letter from exactly where the knob rests.
 */
export function CoverNote({ eventId, title, job }: { eventId: string; title: string; job?: JobEvent }) {
  const { api, sample } = useJobs();
  const [dials, setDials] = useState<Dials>(DEFAULT_DIALS);
  // Cover v2: the Spaceship writer. `started` once the owner asks for a note (or a saved one is found).
  const [started, setStarted] = useState<{ initial?: string; checks?: { supported: boolean; unsupported: string[] }[]; letter?: CoverLetterFrame | null } | null>(null);
  // e2e-live #10: the api saves each finished note on the tailoring; reopening the tab shows it again
  // (no request, no model call) instead of offering to write it from scratch.
  const [savedAt, setSavedAt] = useState<string | null>(null);
  // Cover budget: the tailor builds its clients while the owner reads, not on the first rewrite.
  useEffect(() => { void api.coverWarm(); }, [api]);
  useEffect(() => {
    let live = true;
    api.tailoring(eventId).then((t) => {
      const saved = t.cover;
      if (!live || !saved?.text) return;
      setStarted((cur) => {
        if (cur) return cur; // the owner already started writing
        setDials(saved.dials);
        setSavedAt(saved.created_at);
        // Through letterOf: a saved letter's empty lists come back from Firestore as null (final-2: Cover crashed).
        return { initial: saved.text, checks: saved.checks?.map((c) => ({ supported: c.supported === true, unsupported: Array.isArray(c.unsupported) ? c.unsupported.map(String) : [] })), letter: letterOf(saved.letter) };
      });
    }).catch(() => { /* no tailoring yet, or offline: the Write button stays */ });
    return () => { live = false; };
  }, [api, eventId]);

  return (
    <div className="flex w-full max-w-[880px] flex-col gap-4">
      {sample && <SampleNote>Sample note, no model</SampleNote>}
      {savedAt && <p className="t-meta m-0">Saved {new Date(savedAt).toLocaleString(undefined, { dateStyle: "medium", timeStyle: "short" })}</p>}
      {!started ? (
        <div className="tailor-bar flex flex-wrap items-center gap-3">
          <p className="t-meta m-0 flex-1">A short note for {title}, written from your CV and the ad. Every sentence is checked against both.</p>
          <button type="button" className="btn primary t-tab" onClick={() => setStarted({})}>Write a cover note</button>
        </div>
      ) : (
        <SpaceshipWriter base={dials} initial={started.initial} initialChecks={started.checks} initialLetter={started.letter} filename={`cover-${eventId}`}
          write={(d, prefix, signal) => api.cover(eventId, d, prefix, sentences(prefix).length, signal)}
          prewrite={async (d, kept, signal) => {
            for await (const e of api.coverEdit(eventId, d, { mode: "prewrite", from: kept }, signal)) {
              if (e.type === "done") return { prewritten: e.prewritten === true, ...(e.reason ? { reason: e.reason } : {}) };
            }
            return { prewritten: false };
          }}
          variants={async (d, before, ending, signal) => {
            for await (const e of api.coverEdit(eventId, d, { mode: "variants", from: before, after: ending }, signal)) {
              if (e.type === "variants") return { variants: e.variants, ...(e.reason ? { reason: e.reason } : {}) };
            }
            return { variants: [] };
          }} />
      )}
      {job && <CoverHandoff api={api} eventId={eventId} job={job} onRelease={(w) => {
        // Only the tone spokes move the writer's base dials; the writer rewrites past its knob when they change.
        const next = toneDials(w);
        if (sameDials(next, dials) || samePrompt(next, dials)) return;
        setDials(next);
      }} />}
    </div>
  );
}
