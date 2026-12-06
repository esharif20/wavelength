import { letterOf } from "../../lib/coverstream";
import { useEffect, useState } from "react";
import { DEFAULT_DIALS, draftFrame, planOf, readCoverView, samePrompt, sentences, type CoverOutline, type Dials } from "../../lib/cover";
import { setPlan } from "../../lib/covermemory";
import { OutlinePanel } from "../cover/OutlinePanel";
import { sameDials, toneDials } from "../cover/handoff";
import { SpaceshipWriter } from "../cover/SpaceshipWriter";
import { liveParity } from "../../lib/spaceship/parity";
import { SampleNote } from "../shell/Panel";
import { useJobs } from "./JobRadar";
import { CoverHandoff } from "../cover/CoverHandoff";
import { forgetCoverPreview } from "../cover/CoverPreview";
import { forgetCoverCard } from "./CoverCard";
import type { CoverLetterFrame, JobEvent } from "../../lib/jobtypes";

/**
 * The cover note for a kept job: Cover v2's Spaceship writer, fed by POST /cover/{id}/stream (JR-24) with the
 * text before its knob as the prefix: every pass continues the letter from exactly where the knob rests.
 */
/** How long the outline may take before the writer opens without it. */
export const OUTLINE_WAIT_MS = 6000;

export function CoverNote({ eventId, job }: { eventId: string; title: string; job?: JobEvent }) {
  const { api, sample } = useJobs();
  const [dials, setDials] = useState<Dials>(DEFAULT_DIALS);
  // The Spaceship writer opens at once (final-3 F1/F5): a saved letter if there is one, else a fresh draft as soon as
  // the tailoring read answers (the company research was started when the job was opened).
  const [started, setStarted] = useState<{ initial?: string; checks?: { supported: boolean; unsupported: string[] }[]; letter?: CoverLetterFrame | null } | null>(null);
  // e2e-live #10: the api saves each finished note on the tailoring; reopening the tab shows it again
  // (no request, no model call) instead of offering to write it from scratch.
  const [savedAt, setSavedAt] = useState<string | null>(null);
  const [savedText, setSavedText] = useState<string | null>(null);
  /** Bumped by the limit card's "Write it myself": the own-model menu opens on its paste box. */
  const [paste, setPaste] = useState(0);
  // Cover v4 D1: with no saved letter, the outline comes first; the writer opens when the owner writes from it.
  const [outline, setOutline] = useState<CoverOutline | null>(null);
  // Live 2026-12-04: the first outline of a job waited over 30 s on a cold embedder with nothing on the stage.
  const [reading, setReading] = useState(false);
  // Cover budget: the tailor builds its clients while the owner reads, not on the first rewrite.
  useEffect(() => { void api.coverWarm(); }, [api]);
  // Leaving the writer: the Jobs preview of this letter reads it again (it may have been written or rewritten here).
  useEffect(() => () => { forgetCoverPreview(eventId); forgetCoverCard(eventId); }, [eventId]);
  useEffect(() => {
    let live = true;
    let hadSaved = false;
    api.tailoring(eventId).then((t) => {
      const saved = t.cover;
      if (!live || !saved?.text) return;
      hadSaved = true;
      setStarted((cur) => {
        if (cur) return cur; // the owner already started writing
        setDials(saved.dials);
        setSavedAt(saved.created_at);
        setSavedText(saved.text);
        // Through letterOf: a saved letter's empty lists come back from Firestore as null (final-2: Cover crashed).
        return { initial: saved.text, checks: saved.checks?.map((c) => ({ supported: c.supported === true, unsupported: Array.isArray(c.unsupported) ? c.unsupported.map(String) : [] })), letter: letterOf(saved.letter) };
      });
    }).catch(() => undefined).finally(async () => {
      if (!live) return;
      // No outline (the embedder is busy, or no requirement has CV evidence): the writer opens at once, as before.
      // Cover v6: the outline is part of Plan; on the Letter view (the default) the first open is the writer itself.
      if (!hadSaved && api.coverOutline && readCoverView() === "plan") {
        setReading(true);
        // At most OUTLINE_WAIT_MS: past it the writer opens as before (the outline is a help, not a gate).
        const o = await Promise.race([api.coverOutline(eventId).catch(() => null), new Promise<null>((r) => setTimeout(() => r(null), OUTLINE_WAIT_MS))]);
        if (!live) return;
        setReading(false);
        if (o?.outline.length) { setOutline(o); return; }
      }
      setStarted((cur) => cur ?? {});
    });
    return () => { live = false; };
  }, [api, eventId]);

  const ownModel = job && <CoverHandoff api={api} eventId={eventId} job={job} paste={paste} onRelease={(w) => {
    // Only the tone spokes move the writer's base dials; the writer rewrites past its knob when they change.
    const next = toneDials(w);
    if (sameDials(next, dials) || samePrompt(next, dials)) return;
    setDials(next);
  }} />;
  return (
    <div className="cover-col w-full">
    <div className="cover-note mx-auto flex w-full flex-col gap-4">
      {sample && <SampleNote>Sample note, no model</SampleNote>}
      {savedAt && <p className="t-meta m-0">Saved {new Date(savedAt).toLocaleString(undefined, { dateStyle: "medium", timeStyle: "short" })}</p>}
      {reading && !outline && !started && <p className="t-meta m-0" role="status">Reading this job's requirements…</p>}
      {outline && !started && (
        <OutlinePanel outline={outline} onWrite={(o) => { setPlan(eventId, planOf(o)); setOutline(null); setStarted({}); }} />
      )}
      {started && (
        <SpaceshipWriter base={dials} initial={started.initial} initialChecks={started.checks} initialLetter={started.letter} filename={`cover-${eventId}`} writeOn
          menu={ownModel ? { label: "Own model", body: ownModel } : undefined}
          draftFrame={job ? draftFrame(job) : undefined}
          lastDraft={savedText ?? undefined}
          onWriteSelf={() => setPaste((n) => n + 1)}
          parity={!sample && api.coverParity ? liveParity(api.coverParity, eventId) : undefined}
          write={(d, prefix, signal, fresh, fast, steer) => api.cover(eventId, d, prefix, sentences(prefix).length, signal, fresh, fast, steer)}
          check={sample ? undefined : (text) => api.checkCover(eventId, text)}
          prewrite={async (d, kept, signal) => {
            for await (const e of api.coverEdit(eventId, d, { mode: "prewrite", from: kept }, signal)) {
              if (e.type === "done") return { prewritten: e.prewritten === true, ...(e.reason ? { reason: e.reason } : {}), ...(e.text ? { text: e.text } : {}) };
            }
            return { prewritten: false };
          }}
          axes={(text) => api.coverAxes(eventId, text)}
          lean={async (d, before, para, after, axis, pull, signal) => {
            for await (const e of api.coverEdit(eventId, d, { mode: "lean", from: before, after, para, axis, pull }, signal)) {
              if (e.type === "done") return { ...(e.text ? { text: e.text } : {}), ...(e.refused ? { refused: e.refused } : {}) };
            }
            return { refused: "no answer" };
          }}
          gist={async (span, letterText) => {
            for await (const e of api.coverEdit(eventId, dials, { mode: "gist", from: letterText, para: span }, new AbortController().signal)) {
              if (e.type === "done") return e.gist ? { gist: e.gist, ...(e.low !== undefined && e.high !== undefined ? { low: e.low, high: e.high } : {}) } : { refused: e.refused ?? "no answer" };
            }
            return { refused: "no answer" };
          }}
          meter={async (letterText, themes) => {
            for await (const e of api.coverEdit(eventId, dials, { mode: "meter", from: letterText, themes }, new AbortController().signal)) {
              if (e.type === "done") return e.meters ?? [];
            }
            return [];
          }}
          alts={async (d, before, para, after, signal) => {
            for await (const e of api.coverEdit(eventId, d, { mode: "alts", from: before, after, para }, signal)) {
              if (e.type === "done") return { alts: e.alts ?? [], ...(e.refused ? { refused: e.refused } : {}) };
            }
            return { alts: [], refused: "no answer" };
          }}
          spokes={async (d, before, rest, after, signal) => {
            for await (const e of api.coverEdit(eventId, d, { mode: "spokes", from: before, after, para: rest }, signal)) {
              if (e.type === "done") return { spokes: e.spokes ?? [], ...(e.best ? { best: e.best } : {}), ...(e.refused ? { refused: e.refused } : {}) };
            }
            return { spokes: [], refused: "no answer" };
          }}
          select={(d, s, signal) => api.coverEdit(eventId, d, { mode: "select", from: s.before, para: s.para, after: s.after, themes: s.themes.map((t) => ({ ...t, gist: "", weight: "touch" as const })), locked: s.locked }, signal)}
          aim={async (d, before, span, after, evidence, signal) => {
            for await (const e of api.coverEdit(eventId, d, { mode: "aim", from: before, after, para: span, evidence }, signal)) {
              if (e.type === "done") return { ...(e.text ? { text: e.text } : {}), ...(e.refused ? { refused: e.refused } : {}), ...(e.checks ? { checks: e.checks } : {}) };
            }
            return { refused: "no answer" };
          }}
          onBase={(next) => { if (!sameDials(next, dials) && !samePrompt(next, dials)) setDials(next); }}
          keep={async (text) => { for await (const e of api.coverEdit(eventId, dials, { mode: "restore", from: text }, new AbortController().signal)) void e; }}
          variants={async (d, before, ending, signal) => {
            for await (const e of api.coverEdit(eventId, d, { mode: "variants", from: before, after: ending }, signal)) {
              if (e.type === "variants") return { variants: e.variants, ...(e.reason ? { reason: e.reason } : {}) };
            }
            return { variants: [] };
          }} />
      )}
    </div>
    </div>
  );
}
