import { planFor, preferred } from "./covermemory";
import type { WireSteering } from "./spaceship/steerwire";
import { themesFor, type ThemeWire } from "./coveremphasis";

/** The paragraph a rewrite from `from` writes into: the next one after a blank line, else the one `from` ends in. */
export function paraAt(from: string): number {
  if (!from.trim()) return 0;
  const n = from.replace(/\s+$/, "").split(/\n\s*\n/).length;
  return /\n\s*\n\s*$/.test(from) ? n : n - 1;
}
// GET /cover/{event_id}/stream (JR-24, lane profile) as the CoverWriter's source (JR-25, lane ui2).
// SSE frames: chunk {text, para} · draws {para, start, sentences[{text, bullet_id, bullet, score}]} ·
// check {para, sentences[{text, supported, unsupported[]}]} · done · error.
// A dial change aborts the fetch and reopens with from = the text already shown, sent in a POST body.
import { ApiRequestError, type OpenStream } from "./api";
import { claimReason, isUnchecked, sentences, type CoverEvent, type Dials } from "./cover";
import type { CompanyFact, CoverLetterFrame } from "./jobtypes";
import type { Spoke } from "./coverspokes";

export interface CoverFrame { event: string; data: unknown }

/** The window event a `trimmed` frame becomes (W5). */
export const TRIMMED_EVENT = "wl:cover-trimmed";

/** Splits an SSE byte stream into frames ("event:" and "data:" lines, a blank line ends a frame). */
export async function* sseFrames(body: ReadableStream<Uint8Array>, signal?: AbortSignal): AsyncGenerator<CoverFrame> {
  const reader = body.getReader();
  const dec = new TextDecoder();
  let buf = "";
  try {
    for (;;) {
      if (signal?.aborted) return;
      const { value, done } = await reader.read();
      if (done) break;
      buf += dec.decode(value, { stream: true });
      let cut;
      while ((cut = buf.search(/\r?\n\r?\n/)) >= 0) {
        const raw = buf.slice(0, cut);
        buf = buf.slice(buf.slice(cut).match(/^\r?\n\r?\n/)![0].length + cut);
        let event = "message";
        const data: string[] = [];
        for (const line of raw.split(/\r?\n/)) {
          if (line.startsWith("event:")) event = line.slice(6).trim();
          else if (line.startsWith("data:")) data.push(line.slice(5).replace(/^ /, ""));
        }
        if (!data.length) continue;
        const text = data.join("\n");
        let parsed: unknown = text;
        try { parsed = JSON.parse(text); } catch { /* plain text data */ }
        yield { event, data: parsed };
      }
    }
  } finally {
    reader.releaseLock();
  }
}

/** JR-24 frames as CoverWriter events. `shown` is the text kept from before (the `from` sent). */
export async function* coverEvents(frames: AsyncIterable<CoverFrame>, shown = ""): AsyncGenerator<CoverEvent> {
  let text = shown;
  let para = shown ? shown.split(/\n{2,}/).length - 1 : 0;
  for await (const f of frames) {
    const d = (f.data ?? {}) as Record<string, unknown>;
    const kind = f.event !== "message" ? f.event : String(d.type ?? "");
    if (kind === "chunk") {
      const p = Number(d.para ?? para);
      let t = String(d.text ?? "");
      // A new paragraph starts on a blank line, so the note keeps its paragraphs. Owner 03:50: only ever one blank
      // line, counting the newlines the text already ends with (a paragraph's last chunk can end in "\n\n", and adding
      // another two left three blank lines), and none from inside a chunk beyond that.
      const tail = /\n*$/.exec(text)![0].length;
      if (p > para && text.trim()) t = "\n".repeat(Math.max(0, 2 - tail)) + t.replace(/^\s+/, "");
      else if (tail) t = t.replace(/^\n+/, (m) => "\n".repeat(Math.min(m.length, Math.max(0, 2 - tail))));
      t = t.replace(/\n{3,}/g, "\n\n");
      para = Math.max(para, p);
      text += t;
      yield { type: "token", text: t };
    } else if (kind === "check") {
      // Sentence numbers in the check are within its paragraph; the writer counts across the note.
      const paras = text.split(/\n{2,}/);
      const before = paras.slice(0, Number(d.para ?? 0)).reduce((n, x) => n + sentences(x).length, 0);
      const list = Array.isArray(d.sentences) ? (d.sentences as { supported?: boolean; unsupported?: string[] }[]) : [];
      for (let i = 0; i < list.length; i++) {
        const s = list[i];
        const miss = (s.unsupported ?? []).map(String);
        // "not checked" (a spent cap, a busy counter): no verdict either way, so no mark; the writer shows it as
        // not checked yet. A real miss is named by its words, never with a "not checked" beside it.
        if (isUnchecked({ supported: s.supported === true, unsupported: miss })) continue;
        yield s.supported === false || miss.length
          ? { type: "claim", sentence: before + i, ok: false, reason: claimReason(miss) ?? undefined }
          : { type: "claim", sentence: before + i, ok: true };
      }
    } else if (kind === "draws") {
      // Like check: positions are within the paragraph (from `start`); the writer counts across the note.
      const paras = text.split(/\n{2,}/);
      const before = paras.slice(0, Number(d.para ?? 0)).reduce((n, x) => n + sentences(x).length, 0) + Number(d.start ?? 0);
      if (Array.isArray(d.requirements)) yield { type: "requirements", list: (d.requirements as unknown[]).map(String) };
      const list = Array.isArray(d.sentences) ? (d.sentences as { bullet?: string | null; score?: number; reqs?: unknown; near?: unknown }[]) : [];
      for (let i = 0; i < list.length; i++) {
        const s = list[i];
        yield { type: "draws", sentence: before + i, bullet: s.bullet ?? null, score: Number(s.score ?? 0),
          ...(Array.isArray(s.reqs) ? { reqs: (s.reqs as unknown[]).map(Number) } : {}),
          ...(Array.isArray(s.near) ? { near: (s.near as { bullet_id?: unknown; text?: unknown; score?: unknown }[]).map((n) => ({ bullet_id: String(n.bullet_id ?? ""), ...(typeof n.text === "string" ? { text: n.text } : {}), score: Number(n.score ?? 0) })) } : {}) };
      }
    } else if (kind === "flag") {
      const p = Number(d.para);
      if (d.kind === "restates_ad" && Number.isInteger(p) && p >= 0 && typeof d.message === "string")
        yield { type: "flag", para: p, kind: "restates_ad", message: d.message.slice(0, 120) };
    } else if (kind === "scope") {
      const a = Number(d.start), b = Number(d.end);
      if (Number.isInteger(a) && Number.isInteger(b) && 0 <= a && a <= b) yield { type: "scope", start: a, end: b };
    } else if (kind === "source") {
      if (d.provider === "cache" || d.provider === "cerebras" || d.provider === "gemini") yield { type: "source", provider: d.provider };
    } else if (kind === "variants") {
      // Model output, checked: strings of sane length, booleans as sent, at most four.
      const list = Array.isArray(d.variants) ? (d.variants as { text?: unknown; supported?: unknown; unsupported?: unknown }[]) : [];
      yield { type: "variants", variants: list.slice(0, 4).flatMap((v) => (typeof v.text === "string" && v.text.trim() && v.text.length <= 400
        ? [{ text: v.text, supported: v.supported === true, unsupported: Array.isArray(v.unsupported) ? v.unsupported.map(String) : [] }] : [])),
        ...(typeof d.reason === "string" ? { reason: d.reason } : {}), provider: typeof d.provider === "string" ? d.provider : null };
    } else if (kind === "facts") {
      yield { type: "facts", facts: factsOf(d.facts), unverified: Array.isArray(d.unverified) ? d.unverified.map(String).slice(0, 8) : [],
        ...(typeof d.error === "string" ? { error: d.error } : {}) };
    } else if (kind === "done") {
      const cap = d.cap as { left?: unknown; limit?: unknown } | null | undefined;
      yield { type: "done", ...(typeof d.text === "string" ? { text: d.text } : {}),
        ...(cap && Number.isFinite(Number(cap.left)) && Number(cap.limit) > 0 ? { cap: { left: Number(cap.left), limit: Number(cap.limit) } } : {}),
        ...(letterOf(d.letter) ? { letter: letterOf(d.letter)! } : {}),
        ...(d.provider === "cache" || d.provider === "cerebras" || d.provider === "gemini" ? { provider: d.provider } : {}),
        ...(typeof d.prewritten === "boolean" ? { prewritten: d.prewritten } : {}),
        ...(typeof d.reason === "string" ? { reason: d.reason.slice(0, 40) } : {}),
        ...(typeof d.refused === "string" ? { refused: d.refused.slice(0, 60) } : {}),
        ...(typeof d.gist === "string" ? { gist: d.gist.slice(0, 200) } : {}),
        ...(typeof d.low === "number" && typeof d.high === "number" ? { low: d.low, high: d.high } : {}),
        ...(Array.isArray(d.meters) ? { meters: (d.meters as unknown[]).slice(0, 6).map((r) => (Array.isArray(r) ? r.map(Number).filter(Number.isFinite) : [])) } : {}),
        ...(Array.isArray(d.spokes) ? { spokes: spokesOf(d.spokes), ...(typeof d.best === "string" ? { best: d.best } : {}) } : {}),
        ...(d.gap && typeof (d.gap as { requirement?: unknown }).requirement === "string" ? { gap: { requirement: String((d.gap as { requirement: string }).requirement).slice(0, 200) } } : {}),
        ...(d.scope && Number.isInteger((d.scope as { start?: unknown }).start) && Number.isInteger((d.scope as { end?: unknown }).end)
          ? { scope: { start: (d.scope as { start: number }).start, end: (d.scope as { end: number }).end } } : {}),
        ...(typeof d.micro_usd === "number" ? { micro_usd: d.micro_usd } : {}),
        ...(typeof (d.timing as { first_ms?: unknown } | undefined)?.first_ms === "number" ? { first_ms: (d.timing as { first_ms: number }).first_ms } : {}),
        ...(Array.isArray(d.alts) ? { alts: (d.alts as unknown[]).filter((x): x is string => typeof x === "string" && !!x.trim() && x.length <= 2000).slice(0, 3) } : {}),
        ...(Array.isArray(d.checks) ? { checks: (d.checks as { supported?: unknown; unsupported?: unknown }[]).slice(0, 8).map((c) => ({ supported: c.supported === true, unsupported: Array.isArray(c.unsupported) ? c.unsupported.map(String) : [] })) } : {}) };
      return;
    } else if (kind === "trimmed") {
      // Cover release 2 I3/W5: the server cut a steered continuation before a claim it could not find in the CV, the
      // ad or the letter. The writer's notice listens (no CoverEvent: the text already ends where it was cut).
      if (typeof window !== "undefined") window.dispatchEvent(new CustomEvent(TRIMMED_EVENT, { detail: { reason: typeof d.reason === "string" ? d.reason.slice(0, 200) : "" } }));
    } else if (kind === "error") {
      throw new ApiRequestError(0, (d.code as "invalid") ?? "invalid", String(d.message ?? "The writer stopped."));
    }
  }
}

/**
 * One writing pass: opens the stream from `fromSentence` (the shown sentences become `from`), and tells
 * the writer to drop anything after them first. Aborting `signal` closes the fetch.
 */
/** `fresh`: a Regenerate (cover v3). Without it a draft from nothing gets the stored letter back, with no model call. */
/** `fast` (cover v5): a first draft on Cerebras once today's letters are used; never a letter. */
/** `steer` (Spaceship parity): the key phrases and controls a continuation is led by; sent only after kept text. */
export async function* coverSource(open: OpenStream, eventId: string, dials: Dials, shownText: string, fromSentence: number, signal: AbortSignal, fresh = false, fast = false, steer?: WireSteering): AsyncGenerator<CoverEvent> {
  const kept = sentences(shownText).slice(0, fromSentence).join("");
  if (fromSentence > 0 || shownText) yield { type: "cancel", from: fromSentence };
  // POST: the kept text is the owner's letter, and URLs end up in request logs (e2e-live #9).
  const round = (v: number) => Math.round(v * 100) / 100;
  const body = await open(`/cover/${encodeURIComponent(eventId)}/stream`, signal,
    { warmth: round(dials.warmth), technical: round(dials.technical), length: round(dials.length), ...(kept ? { from: kept } : {}), ...(fresh ? { fresh: true } : {}),
      ...(fast && !kept ? { fast: true } : {}),
      ...(kept && steer?.leads.length ? { leads: steer.leads } : {}),
      ...(kept && steer?.controls.length ? { controls: steer.controls } : {}),
      // The bar #7: a first draft hears which CV lines the owner chose in earlier letters.
      ...(!kept && preferred().length ? { prefer: preferred() } : {}),
      ...(!kept && planFor(eventId) ? { plan: planFor(eventId) } : {}),
      // F emphasis: the owner's themes, less the ones already on target in the paragraph this pass writes into.
      ...(themesFor(eventId, kept ? paraAt(kept) : undefined).length ? { themes: themesFor(eventId, kept ? paraAt(kept) : undefined) } : {}) });
  yield* coverEvents(sseFrames(body, signal), kept);
}

/** What a cover edit asks for: a pre-write of the note from `from` that the api does not store (prefetch), one
 *  sentence between `from` and `after` (sentence), or `from` stored as the note with no model call (restore). */
export interface CoverEdit {
  mode: "prefetch" | "sentence" | "restore" | "variants" | "prewrite" | "lean" | "aim" | "alts" | "gist" | "meter" | "spokes" | "select"; from: string; after?: string;
  /** select (cover v7): sentences the owner locked; never rewritten. */
  locked?: string[];
  /** meter (F emphasis): the themes to measure the letter (`from`) against. */
  themes?: ThemeWire[];
  /** aim (cover v4, the bar #2): the span is `para`; the evidence to use instead ("bullet:<id>" or "fact:<n>"). */
  evidence?: string;
  /** lean (cover v3 C2+C3): the paragraph between `from` and `after`, the job axis and the pull (-1 to 1). */
  para?: string; axis?: number; pull?: number;
}

/**
 * Spaceship batch 2. A sentence rewrite's events number its one sentence 0 (the writer puts it in place); a
 * prefetch's events continue from `from`, like a dial restart, but without the leading cancel (the writer
 * replays them only if the owner releases on that band).
 */
export async function* coverEditSource(open: OpenStream, eventId: string, dials: Dials, edit: CoverEdit, signal: AbortSignal): AsyncGenerator<CoverEvent> {
  const round = (v: number) => Math.round(v * 100) / 100;
  const body = await open(`/cover/${encodeURIComponent(eventId)}/stream`, signal,
    { warmth: round(dials.warmth), technical: round(dials.technical), length: round(dials.length), mode: edit.mode, from: edit.from, ...(edit.after ? { after: edit.after } : {}),
      ...(edit.mode === "lean" ? { para: edit.para ?? "", axis: edit.axis ?? -1, pull: edit.pull ?? 0 } : {}),
      ...(edit.mode === "aim" ? { para: edit.para ?? "", evidence: edit.evidence ?? "" } : {}),
      ...(edit.mode === "alts" || edit.mode === "gist" || edit.mode === "spokes" ? { para: edit.para ?? "" } : {}),
      ...(edit.mode === "select" ? { para: edit.para ?? "", locked: edit.locked ?? [] } : {}),
      ...(edit.mode === "meter" || edit.mode === "select" ? { themes: edit.themes ?? [] }
        : edit.mode !== "gist" && edit.mode !== "restore" && themesFor(eventId, paraAt(edit.from)).length ? { themes: themesFor(eventId, paraAt(edit.from)) } : {}) });
  yield* coverEvents(sseFrames(body, signal), edit.mode === "prefetch" ? edit.from : "");
}

/** The done event's letter frame, if it has a usable one. */
export function letterOf(v: unknown): CoverLetterFrame | null {
  const l = v as Partial<CoverLetterFrame> | null | undefined;
  if (!l || !Array.isArray(l.header) || typeof l.salutation !== "string" || !Array.isArray(l.sign_off)) return null;
  const strs = (a: unknown) => (Array.isArray(a) ? a.map(String) : []);
  return { header: strs(l.header), salutation: l.salutation, sign_off: strs(l.sign_off), words: Number(l.words ?? 0), lint: strs(l.lint),
    ...(Array.isArray(l.facts) ? { facts: factsOf(l.facts) } : {}),
    ...(l.style === "example" || l.style === "prompt" || l.style === "default" ? { style: l.style } : {}),
    ...(l.fast_draft === true ? { fast_draft: true } : {}),
    ...(Number(l.target) > 0 && Number(l.cap) > 0 ? { target: Number(l.target), cap: Number(l.cap) } : {}),
    ...(Array.isArray(l.lengths) ? { lengths: l.lengths.map((x) => ({ para: Number(x.para), name: String(x.name), words: Number(x.words), min: Number(x.min), max: Number(x.max), ok: !!x.ok })) } : {}) };
}

/** Model output, checked: text plus https sources only (a source link is shown to the owner, never fetched here). */
export function factsOf(v: unknown): CompanyFact[] {
  if (!Array.isArray(v)) return [];
  return v.slice(0, 8).flatMap((f) => {
    const x = f as { text?: unknown; sources?: unknown };
    const sources = (Array.isArray(x.sources) ? x.sources : []).flatMap((s) => {
      const y = s as { title?: unknown; url?: unknown };
      const url = String(y.url ?? "");
      return /^https:\/\/[^\s"<>]+$/.test(url) ? [{ title: String(y.title ?? "").slice(0, 200) || new URL(url).hostname, url }] : [];
    });
    return typeof x.text === "string" && x.text.trim() && sources.length ? [{ text: x.text.slice(0, 400), sources }] : [];
  });
}

/** Model output, checked: at most four spokes with a short label and a continuation of sane length. */
export function spokesOf(v: unknown[]): Spoke[] {
  return v.slice(0, 4).flatMap((x) => {
    const s = x as Partial<Spoke> | null;
    if (!s || typeof s.id !== "string" || typeof s.text !== "string" || !s.text.trim() || s.text.length > 2000 || typeof s.label !== "string") return [];
    const kind = s.kind === "answer" || s.kind === "fact" ? s.kind : "cv";
    const values = Object.fromEntries(Object.entries(s.values ?? {}).filter((e): e is [string, number] => typeof e[1] === "number"));
    return [{ id: s.id.slice(0, 64), kind, label: s.label.slice(0, 40), text: s.text, values }];
  });
}
