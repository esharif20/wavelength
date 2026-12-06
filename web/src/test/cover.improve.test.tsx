// Cover release 2 (.tsf/briefs/cover-improve-1.md) web items W1 to W5: requirement pins and their count, evidence on
// pins, versions, job axes first in the fan, and the trimmed notice.
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeAll, describe, expect, it, vi } from "vitest";
import { SpaceshipWriter } from "../components/cover/SpaceshipWriter";
import { coverEvents, TRIMMED_EVENT, type CoverFrame } from "../lib/coverstream";
import type { CoverEvent, Dials } from "../lib/cover";
import { createJobsApi } from "../lib/jobsapi";
import { hudNodesOf, FROM_AD } from "../lib/spaceship/futurehud";
import { createLookahead, dimensionOf } from "../lib/spaceship/lookahead";
import { startAttention } from "../lib/spaceship/attention";
import { lastSentences, liveParity, MAX_TEXT, simParity, tailOf, type ParitySources, type ReqSource } from "../lib/spaceship/parity";
import { createReqPins, leadOfLine } from "../lib/spaceship/reqpins";
import { storyLayoutOf } from "../lib/spaceship/storylayout";
import { dragBackAndRest, steerByAdPhrase } from "./knobgesture";

const BASE: Dials = { warmth: 0.5, technical: 0.5, length: 0.5 };
const LETTER = "I build feature stores in Go at Kestrel. I ran Kubernetes in production for two years. I would like to talk.";

beforeAll(() => {
  const p = Element.prototype as unknown as Record<string, unknown>;
  p.setPointerCapture ??= () => {};
  p.releasePointerCapture ??= () => {};
  p.hasPointerCapture ??= () => false;
});

/** Requirement 0 is shown by the first sentence, requirement 1 by none. */
const fakeReqs = () => vi.fn<ReqSource>(async (sentences) => ({
  reqs: ["Feature stores", "Rust"],
  hits: sentences.flatMap(({ i }) => [{ req: 0, i, p: i === 0 ? 0.95 : 0.2 }, { req: 1, i, p: 0.1 }]),
}));

describe("W1 requirement pins", () => {
  it("scores the shown sentences once after the text holds, and pins each requirement shown at 0.8 or more", async () => {
    const layer = document.createElement("div");
    const source = fakeReqs();
    const changed = vi.fn();
    const pins = createReqPins({ source, layer, onChange: changed });
    const story = storyLayoutOf([LETTER], LETTER);
    pins.follow(story);
    pins.follow(story);
    await vi.waitFor(() => expect(source).toHaveBeenCalledTimes(1), { timeout: 2000 });
    expect(source.mock.calls[0][0].map((s) => s.text)).toEqual(["I build feature stores in Go at Kestrel.", "I ran Kubernetes in production for two years.", "I would like to talk."]);
    await vi.waitFor(() => expect(pins.pins()).toHaveLength(1));
    expect(pins.pins()[0]).toMatchObject({ label: "Feature stores", sentence: { start: 0 } });
    expect(pins.covers()).toMatchObject({ covered: 1, total: 2 });
    expect(layer.querySelectorAll(".req-pin")).toHaveLength(1);
    // The same text again asks nothing: every sentence is scored.
    pins.follow(story);
    await new Promise((r) => setTimeout(r, 900));
    expect(source).toHaveBeenCalledTimes(1);
    pins.dispose();
    expect(layer.querySelector(".req-pin")).toBeNull();
  });

  it("takes scores that rode on a control's realize call, so the pass end asks nothing more", async () => {
    const listen: NonNullable<ParitySources["onReqs"]> = new Set();
    const source = fakeReqs();
    const pins = createReqPins({ source, listen, layer: document.createElement("div"), onChange: () => {} });
    const story = storyLayoutOf([LETTER], LETTER);
    const sentences = ["I build feature stores in Go at Kestrel.", "I ran Kubernetes in production for two years.", "I would like to talk."].map((text, i) => ({ i, text }));
    for (const f of listen) f({ reqs: ["Kubernetes"], hits: [{ req: 0, i: 1, p: 0.9 }] }, sentences);
    pins.follow(story);
    await new Promise((r) => setTimeout(r, 900));
    expect(source).not.toHaveBeenCalled();
    expect(pins.pins().map((p) => p.label)).toEqual(["Kubernetes"]);
    pins.dispose();
  });
});

describe("W2 evidence", () => {
  it("leads with a CV line's longest word and the words around it", () => {
    expect(leadOfLine("Built a self-hosted feature store in Go and PostgreSQL serving models")).toEqual({
      before: "Built a ", keyword: "self-hosted", after: " feature store in Go" });
    expect(leadOfLine("   ")).toBeUndefined();
  });

  it("reads each hit's CV line from the realize answer, and asks reqs in the same call", async () => {
    const call = vi.fn(async () => ({
      hits: [{ control: 0, i: 0, p: 0.9, evidence: { bullet_id: "b1", text: "Built a feature store." } }],
      reqs: ["Python"], req_hits: [{ req: 0, i: 0, p: 0.7, evidence: null }],
    }));
    const api = createJobsApi(call as never);
    const got = await api.coverParity!.realize("e1", [{ dimension: "tone", value: "plain", strength: "moderate" }], [{ i: 0, text: "x." }], true);
    expect(call).toHaveBeenCalledWith("POST", "/cover/e1/realize", expect.objectContaining({ reqs: true }));
    expect(got.hits[0].evidence).toEqual({ bullet_id: "b1", text: "Built a feature store." });
    expect(got.req_hits![0]).toEqual({ req: 0, i: 0, p: 0.7 });
  });
});

describe("a letter past the tailor's text cap", () => {
  it("sends the end of the text to look-ahead and relevance, and the last sentences to links with their indices kept", async () => {
    const long = Array.from({ length: 900 }, (_, i) => `word${i}`).join(" ");
    const tail = tailOf(long);
    expect(tail.length).toBeLessThanOrEqual(MAX_TEXT);
    expect(long.endsWith(tail) && /^word\d+ /.test(tail)).toBe(true);
    expect(tailOf("short")).toBe("short");
    const sentences = Array.from({ length: 300 }, (_, i) => `Sentence number ${i} is here.`);
    const { from, kept } = lastSentences(sentences);
    expect(kept.join(" ").length).toBeLessThanOrEqual(MAX_TEXT);
    expect(kept.join(" ").length + 1 + sentences[from - 1].length).toBeGreaterThan(MAX_TEXT);
    const api = { lookahead: vi.fn(async () => ({ phrases: [], dims: [] })), links: vi.fn(async () => [{ i: 0, s: 0.5 }]), relevance: vi.fn(async () => []), realize: vi.fn() };
    const live = liveParity(api as never, "e1");
    await live.lookahead(long, [], new AbortController().signal);
    expect((api.lookahead.mock.calls[0] as unknown[])[1]).toBe(tail);
    const got = [];
    for await (const x of live.influence(sentences, { kind: "box", text: "x" } as never, new AbortController().signal)) got.push(x);
    expect(got).toEqual([{ index: from, strength: 0.5 }]);
  });
});

describe("a double click reveals boxes", () => {
  it("from the last phrases that came back when its own look-ahead call is refused (live: 429 while a pass streamed)", async () => {
    let n = 0;
    const fetch = vi.fn(async () => {
      if (n++ === 0) return { phrases: ["built a [feature] store"], dims: [] };
      throw Object.assign(new Error("fast_unavailable"), { status: 429 });
    });
    const la = createLookahead(fetch, () => []);
    const reveal = async (text: string) => { const got = []; for await (const b of la.attention(text, new AbortController().signal)) got.push(b); return got; };
    expect(await reveal("I built a feature store in Go.")).toHaveLength(1);
    // The text grew (a new key), the call is refused: the prefetched phrase is still in the text, so it shows.
    const boxes = await reveal("I built a feature store in Go. It serves models.");
    expect(fetch).toHaveBeenCalledTimes(2);
    expect(boxes).toEqual([{ keyword: 3, before: 2, after: 1 }]);
    // A phrase no longer in the text is not shown.
    expect(await reveal("I wrote a scheduler in Rust. It is fast.")).toEqual([]);
  });
});

describe("reveal priority", () => {
  it("marks only a reveal's fresh look-ahead call reveal: true", async () => {
    const fetch = vi.fn(async (_t: string, _n: string[], _s: AbortSignal, _r?: boolean) => ({ phrases: ["built a [feature] store"], dims: [] }));
    const la = createLookahead(fetch, () => []);
    const drain = async (g: AsyncIterable<unknown>) => { for await (const _ of g) { /* boxes */ } };
    await drain(startAttention(la.attention, "I built a feature store in Go."));
    expect(fetch.mock.calls[0][3]).toBe(false);
    // The same text again on a reveal: the cached answer, no call.
    await drain(startAttention(la.attention, "I built a feature store in Go.", { reveal: true }));
    expect(fetch).toHaveBeenCalledTimes(1);
    await drain(startAttention(la.attention, "I built a feature store in Go. It serves models.", { reveal: true }));
    expect(fetch.mock.calls[1][3]).toBe(true);
  });

  it("sends reveal in the body only when set", async () => {
    const call = vi.fn(async () => ({ phrases: [], dims: [] }));
    const api = createJobsApi(call as never);
    await api.coverParity!.lookahead("e1", "One.", []);
    await api.coverParity!.lookahead("e1", "One.", [], true);
    expect(call.mock.calls.map((c) => (c as unknown[])[2])).toEqual([{ text: "One.", taken: [] }, { text: "One.", taken: [], reveal: true }]);
  });
});

describe("W4 job axes first in the fan", () => {
  it("keeps a job axis a choice, puts job axes first, and tags them in the fan", async () => {
    expect(dimensionOf({ name: "warmth", options: ["Feature stores", "Kubernetes"], source: "job" })).toEqual({ name: "warmth", source: "job", kind: "choice", options: ["Feature stores", "Kubernetes"] });
    const la = createLookahead(async () => ({ phrases: [], dims: [
      { name: "tone", options: ["formal", "plain"], source: "catalogue" },
      { name: "emphasis", options: ["feature stores", "model serving"], source: "job" },
    ] }), () => []);
    const names: string[] = [];
    for await (const d of la.dimensions({ text: "One. Two.", leads: [], taken: [] }, new AbortController().signal)) names.push(d.name);
    expect(names.slice(0, 2)).toEqual(["emphasis", "tone"]); // cover feel 3 B: the catalogue fills the rest
    const nodes = hudNodesOf({ center: { x: 0, y: 0 }, rimRadius: 60, axis: 0, view: { phase: "choosing", names, fromAd: [true, false] }, readout: [], knob: { swing: 0, distance: 80, radius: 8 } });
    const tagged = nodes.filter((n) => n.querySelector?.("tspan[data-tag]"));
    expect(tagged).toHaveLength(1);
    expect(tagged[0].textContent).toBe(`emphasis ${FROM_AD}`);
  });
});

describe("W1, W3, W5 in the writer", () => {
  it("shows the requirement count, keeps passes as versions to restore, and says when a pass was trimmed", async () => {
    let pass = 0;
    const write = async function* (_d: Dials, prefix: string): AsyncGenerator<CoverEvent> {
      pass += 1;
      if (pass === 1) { yield { type: "token", text: LETTER }; yield { type: "done" }; return; }
      // A steered pass the server cut before an invented number: the trimmed frame, then the text it kept.
      const frames = (async function* (): AsyncGenerator<CoverFrame> {
        yield { event: "trimmed", data: { reason: "40% is not in the CV" } };
        yield { event: "chunk", data: { text: " I keep runbooks short.", para: 0 } };
        yield { event: "done", data: {} };
      })();
      yield* coverEvents(frames, prefix);
    };
    const reqs = fakeReqs();
    render(<SpaceshipWriter write={write} base={BASE} parity={{ ...simParity, reqs, onReqs: new Set(), evidence: new Map() }} />);
    expect(await screen.findByTestId("cover-covers", {}, { timeout: 4000 })).toHaveTextContent("Covers 1 of 2 requirements");
    expect(screen.queryByText("Stopped before an unsupported claim")).toBeNull();
    // Back four words, then a drag back and rest writes on from the knob: a second pass, trimmed.
    const knob = document.querySelector<HTMLElement>(".sp-main")!;
    act(() => { knob.focus(); });
    fireEvent.keyDown(knob, { key: "End" });
    for (let i = 0; i < 4; i++) fireEvent.keyDown(knob, { key: "ArrowLeft" });
    await dragBackAndRest(knob);
    await screen.findByText("Stopped before an unsupported claim", {}, { timeout: 4000 });
    const strip = screen.getByRole("navigation", { name: "Versions" });
    const buttons = strip.querySelectorAll("button");
    expect(buttons).toHaveLength(2);
    expect(buttons[1]).toHaveAttribute("aria-current", "true");
    fireEvent.click(buttons[0]);
    await waitFor(() => expect(screen.getByTestId("cover-text").textContent!.replace(/\s+/g, " ").trim()).toBe(LETTER));
    expect(buttons[0]).toHaveAttribute("aria-current", "true");
  }, 15000);

  it("a saved letter opened again is version 1, so one steered pass shows the strip", async () => {
    const write = async function* (): AsyncGenerator<CoverEvent> { yield { type: "token", text: " I keep runbooks short." }; yield { type: "done" }; };
    render(<SpaceshipWriter write={write} base={BASE} initial={LETTER} parity={{ ...simParity, reqs: fakeReqs(), onReqs: new Set(), evidence: new Map() }} />);
    expect(screen.queryByRole("navigation", { name: "Versions" })).toBeNull();
    const knob = document.querySelector<HTMLElement>(".sp-main")!;
    act(() => { knob.focus(); });
    fireEvent.keyDown(knob, { key: "End" });
    for (let i = 0; i < 4; i++) fireEvent.keyDown(knob, { key: "ArrowLeft" });
    await steerByAdPhrase("on-call rotations");
    const strip = await screen.findByRole("navigation", { name: "Versions" }, { timeout: 4000 });
    const buttons = strip.querySelectorAll("button");
    expect(buttons).toHaveLength(2);
    fireEvent.click(buttons[0]);
    await waitFor(() => expect(screen.getByTestId("cover-text").textContent!.replace(/\s+/g, " ").trim()).toBe(LETTER));
  }, 15000);

  it("a trimmed frame becomes the window event the notice listens to", async () => {
    const heard = vi.fn();
    addEventListener(TRIMMED_EVENT, heard);
    for await (const _ of coverEvents((async function* () { yield { event: "trimmed", data: { reason: "x" } } as CoverFrame; })())) { /* none */ }
    removeEventListener(TRIMMED_EVENT, heard);
    expect(heard).toHaveBeenCalledTimes(1);
  });
});
