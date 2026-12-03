import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { useMemo, useState } from "react";
import { CoverWriter } from "../components/cover/CoverWriter";
import type { CoverEdit } from "../lib/coverstream";
import { coverReducer, DEFAULT_DIALS, type Cap, finishedCount, initialCover, mockCoverSource, samePrompt, sentences, toTex, type CoverEvent, type Dials } from "../lib/cover";

describe("cover reducer", () => {
  it("cancels from a sentence and drops its marks", () => {
    let s = initialCover;
    for (const e of [{ type: "token", text: "One. Two. Thr" }, { type: "claim", sentence: 1, ok: false, reason: "no" }] as CoverEvent[]) s = coverReducer(s, e);
    expect(finishedCount(s)).toBe(2);
    s = coverReducer(s, { type: "cancel", from: 1 });
    expect(s.text).toBe("One. ");
    expect(s.unsupported).toEqual({});
    expect(sentences("Hi there. Bye")).toEqual(["Hi there. ", "Bye"]);
  });
  it("escapes tex", () => {
    expect(toTex("R&D at 50% _x_")).toBe("R\\&D at 50\\% \\_x\\_\n");
  });
});

function Harness({ log }: { log: [number, Dials][] }) {
  const [dials, setDials] = useState<Dials>({ ...DEFAULT_DIALS, length: 1 });
  const [from, setFrom] = useState(0);
  const source = useMemo(() => mockCoverSource(dials, from), [from]); // eslint-disable-line react-hooks/exhaustive-deps
  return <CoverWriter source={source} dials={dials} onDials={setDials} onRestart={(n, d) => { log.push([n, d]); setFrom(n); }} />;
}

describe("CoverWriter", () => {
  it("streams, underlines the unsupported sentence with its reason", async () => {
    render(<Harness log={[]} />);
    await waitFor(() => expect(screen.getByRole("status")).toHaveTextContent(/^Checked:/));
    const u = screen.getByText(/Kubernetes migration/);
    expect(u.tagName).toBe("U");
    expect(u).toHaveAttribute("title", "No CV bullet mentions Kubernetes");
    expect(screen.getByText("Sentence 4: No CV bullet mentions Kubernetes")).toBeInTheDocument();
  });
  it("lights the CV bullet each sentence draws on and softly flags sentences with none (JR-68b)", async () => {
    render(<Harness log={[]} />);
    await waitFor(() => expect(screen.getByRole("status")).toHaveTextContent(/^Checked:/));
    const panel = screen.getByRole("region", { name: "Draws on your CV" });
    expect(panel).toHaveTextContent("Sentence 2 draws on: Built a Go service handling 2k requests per second");
    expect(panel).toHaveTextContent("Sentences 1, 3, 4: no CV bullet behind them.");
    expect(screen.getByText(/At Beta I built a Go service/)).toHaveAttribute("title", "Draws on: Built a Go service handling 2k requests per second");
  });
  it("drops draws marks with the sentences a dial change cancels", () => {
    let s = initialCover;
    for (const e of [{ type: "token", text: "One. Two. " }, { type: "draws", sentence: 0, bullet: "b", score: 0.8 }, { type: "draws", sentence: 1, bullet: null, score: 0.4 }] as CoverEvent[]) s = coverReducer(s, e);
    expect(coverReducer(s, { type: "cancel", from: 1 }).draws).toEqual({ 0: { bullet: "b", score: 0.8 } });
  });
  it("restarts from the last finished sentence when a dial is committed", async () => {
    const log: [number, Dials][] = [];
    render(<Harness log={log} />);
    await waitFor(() => expect(screen.getByRole("status")).toHaveTextContent(/^Checked:/));
    const length = screen.getByLabelText(/Length/);
    // jsdom does not move a range on arrow keys, so set the value as the browser would, then release the key.
    fireEvent.change(length, { target: { value: "0.95" } });
    fireEvent.keyUp(length, { key: "ArrowLeft" });
    expect(log).toHaveLength(1);
    expect(log[0][0]).toBe(4);
    expect(log[0][1].length).toBeCloseTo(0.95);
  });
  it("band snap: a warmth or technical release inside the same prompt band reopens nothing; crossing a band does", async () => {
    const log: [number, Dials][] = [];
    render(<Harness log={log} />);
    await waitFor(() => expect(screen.getByRole("status")).toHaveTextContent(/^Checked:/));
    const warmth = screen.getByLabelText(/Warmth/);
    // 0.5 and 0.6 are both "friendly but professional" (services/tailor cover._style): the same prompt, no new stream.
    fireEvent.change(warmth, { target: { value: "0.6" } });
    fireEvent.keyUp(warmth, { key: "ArrowRight" });
    expect(log).toHaveLength(0);
    expect(samePrompt({ ...DEFAULT_DIALS, technical: 0.1 }, { ...DEFAULT_DIALS, technical: 0.3 })).toBe(true);
    expect(samePrompt(DEFAULT_DIALS, { ...DEFAULT_DIALS, length: 0.51 })).toBe(false);
    fireEvent.change(warmth, { target: { value: "0.7" } });
    fireEvent.keyUp(warmth, { key: "ArrowRight" });
    expect(log).toHaveLength(1);
  });
  it("scrubs back: dragging only dims, release rewrites from that sentence, and a same-place release does nothing (JR-68a)", async () => {
    const log: [number, Dials][] = [];
    render(<Harness log={log} />);
    await waitFor(() => expect(screen.getByRole("status")).toHaveTextContent(/^Checked:/));
    const handle = screen.getByLabelText("Rewrite from sentence");
    expect(handle).toHaveAttribute("aria-valuetext", "End of the note, 4 sentences kept");
    // Dragging: sentences past the handle dim, and nothing is asked for.
    fireEvent.change(handle, { target: { value: "1" } });
    expect(log).toHaveLength(0);
    expect(screen.getByText(/I would like to bring/)).toHaveStyle({ textDecoration: "line-through" });
    expect(screen.getByText("Release to keep 1 sentence and rewrite from sentence 2")).toBeInTheDocument();
    fireEvent.pointerUp(handle);
    expect(log).toEqual([[1, expect.objectContaining({ length: 1 })]]);
    // The kept sentence stays verbatim and the rest streams back in.
    await waitFor(() => expect(screen.getByRole("status")).toHaveTextContent(/^Checked:/));
    expect(screen.getByTestId("cover-text").textContent).toMatch(/^I am applying for the Backend Engineer role at Acme\. At Beta/);
    expect(screen.getByText("Pinned at sentence 2: a dial change rewrites from here")).toBeInTheDocument();
    // Released again where it already is, with the same dials: no new stream.
    fireEvent.change(handle, { target: { value: "1" } });
    fireEvent.pointerUp(handle);
    expect(log).toHaveLength(1);
    // A dial change now rewrites from the pin, not from the end.
    const length = screen.getByLabelText(/Length/);
    fireEvent.change(length, { target: { value: "0.95" } });
    fireEvent.keyUp(length, { key: "ArrowLeft" });
    expect(log[1][0]).toBe(1);
  });
  it("shows a stream error", async () => {
    async function* bad(): AsyncGenerator<CoverEvent> { yield { type: "token", text: "Hi. " }; throw new Error("cap reached"); }
    render(<CoverWriter source={bad()} dials={DEFAULT_DIALS} onDials={() => {}} onRestart={() => {}} />);
    expect(await screen.findByRole("alert")).toHaveTextContent("cap reached");
    // Said once, and the writer stops saying it is writing (F7).
    expect(screen.getAllByText("cap reached")).toHaveLength(1);
    expect(screen.queryByText("Writing…")).toBeNull();
  });
  it("says no note yet when the stream fails before any text", async () => {
    async function* bad(): AsyncGenerator<CoverEvent> { throw new Error("Today's AI budget is used up"); }
    render(<CoverWriter source={bad()} dials={DEFAULT_DIALS} onDials={() => {}} onRestart={() => {}} />);
    await screen.findByRole("alert");
    expect(screen.queryByText("Writing…")).toBeNull();
    expect(screen.getByText("No note yet.")).toBeInTheDocument();
  });
});

describe("axe", () => {
  it("finds no violations in the writer or the what-if/taste panels (contrast needs a real browser)", async () => {
    const axe = (await import("axe-core")).default;
    const { WhatIfPanel } = await import("../components/whatif/WhatIfPanel");
    const { TastePanel } = await import("../components/taste/TastePanel");
    const { mockTaste } = await import("../lib/whatif");
    const { container } = render(
      <main>
        <CoverWriter source={mockCoverSource(DEFAULT_DIALS)} dials={DEFAULT_DIALS} onDials={() => {}} onRestart={() => {}} />
        <WhatIfPanel load={async () => ({ skills: [] })} />
        <TastePanel load={mockTaste} accept={async () => {}} />
      </main>,
    );
    await screen.findByText(/^Checked:/);
    await screen.findByText("Backend Engineer, Acme");
    const r = await axe.run(container, { rules: { "color-contrast": { enabled: false } } });
    expect(r.violations.map((v) => `${v.id}: ${v.nodes[0].html}`)).toEqual([]);
  });
});

describe("Requirement pins (Spaceship S2)", () => {
  const pins = () => screen.getByRole("region", { name: "Requirements this note covers" });
  const pin = (name: RegExp) => within(pins()).getByRole("listitem", { name });

  it("pins a requirement beside the sentence that addresses it, solid only after the claim check passes", async () => {
    render(<Harness log={[]} />);
    await waitFor(() => expect(screen.getByRole("status")).toHaveTextContent(/^Checked:/));
    expect(pins()).toHaveTextContent("Covers 2 of 3");
    expect(pin(/^Go services at scale/)).toHaveAttribute("data-state", "met");
    expect(pin(/^Go services at scale/)).toHaveAccessibleName(/sentence 2, checked against your CV/);
    expect(pin(/^Platform team experience/)).toHaveAttribute("data-state", "met");
    // Sentence 4 addresses Kubernetes but the check found no CV bullet for it: it stays dashed, not counted.
    expect(pin(/^Kubernetes in production/)).toHaveAttribute("data-state", "unsupported");
  });

  it("is pending (dashed) while its paragraph's check has not come back", async () => {
    async function* noCheck(): AsyncGenerator<CoverEvent> {
      yield { type: "requirements", list: ["Go services at scale"] };
      yield { type: "token", text: "I built a Go service. " };
      yield { type: "draws", sentence: 0, bullet: "b", score: 0.8, reqs: [0.81] };
    }
    render(<CoverWriter source={noCheck()} dials={DEFAULT_DIALS} onDials={() => {}} onRestart={() => {}} />);
    await waitFor(() => expect(pin(/^Go services at scale/)).toHaveAttribute("data-state", "pending"));
    expect(pins()).toHaveTextContent("Covers 0 of 1");
  });

  it("unpins when the timeline is scrubbed back before the sentence", async () => {
    render(<Harness log={[]} />);
    await waitFor(() => expect(screen.getByRole("status")).toHaveTextContent(/^Checked:/));
    fireEvent.change(screen.getByLabelText("Rewrite from sentence"), { target: { value: "1" } });
    expect(pin(/^Go services at scale/)).toHaveAttribute("data-state", "open");
    expect(pins()).toHaveTextContent("Covers 0 of 3");
  });
});

describe("Focus rail (Spaceship S1)", () => {
  const rail = () => screen.getByRole("region", { name: "What this sentence draws on" });
  const lit = (row: HTMLElement) => Number(row.querySelector<HTMLElement>(".meter")?.dataset.lit);

  it("hovering a sentence lights the bullets it draws on and the requirements it addresses", async () => {
    render(<Harness log={[]} />);
    await waitFor(() => expect(screen.getByRole("status")).toHaveTextContent(/^Checked:/));
    expect(rail()).toHaveTextContent("Point at a sentence or a requirement");
    fireEvent.pointerOver(screen.getByText(/At Beta I built a Go service/));
    expect(rail()).toHaveTextContent("Sentence 2");
    const bullets = within(rail()).getByRole("list", { name: "Draws on" });
    const first = within(bullets).getAllByRole("listitem")[0];
    expect(first).toHaveTextContent("Built a Go service handling 2k requests per second");
    const reqs = within(within(rail()).getByRole("list", { name: "Addresses" })).getAllByRole("listitem");
    const go = reqs.find((r) => /Go services at scale/.test(r.textContent ?? ""))!;
    const k8s = reqs.find((r) => /Kubernetes/.test(r.textContent ?? ""))!;
    // The strongest row fills the meter; the weakest still shows one segment, as measured.
    expect(lit(first)).toBe(10);
    expect(lit(go)).toBeGreaterThan(lit(k8s));
    expect(lit(k8s)).toBeGreaterThanOrEqual(1);
  });

  it("hovering a requirement names the sentences that address it", async () => {
    render(<Harness log={[]} />);
    await waitFor(() => expect(screen.getByRole("status")).toHaveTextContent(/^Checked:/));
    fireEvent.pointerOver(within(screen.getByRole("region", { name: "Requirements this note covers" })).getByRole("listitem", { name: /^Platform team experience/ }));
    expect(rail()).toHaveTextContent("Platform team experience: sentence 3");
  });
});

type EditCall = { dials: Dials; edit: CoverEdit; signal: AbortSignal };
function EditHarness({ calls, log = [], cap, prefetchGate, noteId = "n1" }: { calls: EditCall[]; log?: [number, Dials][]; cap?: Cap; prefetchGate?: Promise<void>; noteId?: string }) {
  const [dials, setDials] = useState<Dials>({ ...DEFAULT_DIALS, length: 1 });
  const [from, setFrom] = useState(0);
  const source = useMemo(() => mockCoverSource(dials, from, 0, cap), [from]); // eslint-disable-line react-hooks/exhaustive-deps
  async function* edit(d: Dials, e: CoverEdit, signal: AbortSignal): AsyncGenerator<CoverEvent> {
    calls.push({ dials: d, edit: e, signal });
    if (e.mode === "restore") { yield { type: "done", text: e.from }; return; }
    if (e.mode === "sentence") {
      for (const w of ["Fresh ", "words ", "here."]) yield { type: "token", text: w };
      yield { type: "claim", sentence: 0, ok: true };
      yield { type: "done", cap: { left: 12, limit: 16 } };
      return;
    }
    if (prefetchGate) await prefetchGate;
    if (signal.aborted) return;
    yield { type: "token", text: d.warmth > 0.66 ? "A warmer close. " : "A formal close. " };
    yield { type: "claim", sentence: 3, ok: true };
    yield { type: "done", cap: { left: 12, limit: 16 } };
  }
  return <CoverWriter noteId={noteId} source={source} dials={dials} onDials={setDials} onEdit={edit}
    onRestart={(n, d) => { log.push([n, d]); setFrom(n); }} />;
}

describe("Sentence rewrite (Spaceship batch 2a)", () => {
  it("rewrites just the clicked sentence with the current dials, in one stream, and Undo puts it back with no model call", async () => {
    const calls: EditCall[] = [];
    render(<EditHarness calls={calls} />);
    await waitFor(() => expect(screen.getByRole("status")).toHaveTextContent(/^Checked:/));
    fireEvent.click(screen.getByText(/At Beta I built a Go service/));
    expect(screen.getByLabelText("Sentence to rewrite")).toHaveValue("1");
    fireEvent.click(screen.getByRole("button", { name: "Rewrite sentence 2" }));
    await waitFor(() => expect(screen.getByTestId("cover-text")).toHaveTextContent("Fresh words here."));
    expect(calls).toHaveLength(1);
    expect(calls[0].edit).toMatchObject({ mode: "sentence", from: "I am applying for the Backend Engineer role at Acme. " });
    expect(calls[0].edit.after?.trim()).toBe("I would like to bring that experience to your platform team. I also ran a Kubernetes migration.");
    expect(calls[0].dials.length).toBe(1);
    const text = screen.getByTestId("cover-text");
    expect(text).not.toHaveTextContent("At Beta");
    expect(text).toHaveTextContent(/^I am applying for the Backend Engineer role at Acme\. Fresh words here\. I would like/);
    fireEvent.click(await screen.findByRole("button", { name: "Undo the rewrite of sentence 2" }));
    expect(text).toHaveTextContent("At Beta I built a Go service");
    await waitFor(() => expect(calls).toHaveLength(2));
    expect(calls[1].edit).toMatchObject({ mode: "restore" });
    expect(calls[1].edit.from).toContain("At Beta I built a Go service");
  });
});

describe("Dwell prefetch (Spaceship batch 2b)", () => {
  const dwell = async (name: RegExp) => {
    const dial = screen.getByLabelText(name).closest("label")!;
    fireEvent.pointerEnter(dial);
    fireEvent.pointerMove(dial);
    await new Promise((r) => setTimeout(r, 350));
    return dial;
  };

  it("resting on a tone dial pre-writes only the next band each way; releasing on one swaps it in with no new stream", async () => {
    const calls: EditCall[] = [];
    const log: [number, Dials][] = [];
    render(<EditHarness calls={calls} log={log} />);
    await waitFor(() => expect(screen.getByRole("status")).toHaveTextContent(/^Checked:/));
    await dwell(/Warmth/);
    await waitFor(() => expect(calls.filter((c) => c.edit.mode === "prefetch")).toHaveLength(2));
    expect(calls.map((c) => c.dials.warmth).sort()).toEqual([0.17, 0.83]);
    // From where a release would continue: after the last finished sentence (no pin set).
    expect(calls[0].edit.from).toBe(sentences(calls[0].edit.from).join("")); expect(calls[0].edit.from).toContain("Kubernetes migration. ");
    await new Promise((r) => setTimeout(r, 20));
    // Resting there again costs nothing: the two bands are cached for the session.
    fireEvent.pointerLeave(screen.getByLabelText(/Warmth/).closest("label")!);
    await dwell(/Warmth/);
    expect(calls).toHaveLength(2);
    const warmth = screen.getByLabelText(/Warmth/);
    fireEvent.change(warmth, { target: { value: "0.9" } });
    fireEvent.keyUp(warmth, { key: "ArrowRight" });
    expect(log).toHaveLength(0); // no new stream: the pre-written band is swapped in
    expect(screen.getByTestId("cover-text")).toHaveTextContent("A warmer close.");
    // And saved as the note, with no model call.
    await waitFor(() => expect(calls.filter((c) => c.edit.mode === "restore")).toHaveLength(1));
  });

  it("does not prefetch with half or less of today's cover calls left", async () => {
    const calls: EditCall[] = [];
    render(<EditHarness calls={calls} noteId="n2" cap={{ left: 8, limit: 16 }} />);
    await waitFor(() => expect(screen.getByRole("status")).toHaveTextContent(/^Checked:/));
    await dwell(/Warmth/);
    expect(calls).toHaveLength(0);
  });

  it("aborts a pre-write still in flight when the pointer leaves the dial", async () => {
    const calls: EditCall[] = [];
    let open!: () => void;
    // Its own note: the pre-writes are cached for the session, so the same note would already have these bands.
    render(<EditHarness calls={calls} noteId="n3" prefetchGate={new Promise((r) => { open = r; })} />);
    await waitFor(() => expect(screen.getByRole("status")).toHaveTextContent(/^Checked:/));
    const dial = await dwell(/Warmth/);
    await waitFor(() => expect(calls).toHaveLength(2));
    fireEvent.pointerLeave(dial);
    expect(calls.every((c) => c.signal.aborted)).toBe(true);
    open();
  });
});

describe("final-live P2 fixes", () => {
  it("says what the check found instead of a bare Done, and lists flagged sentences once when the page renders the note", async () => {
    render(<Harness log={[]} />);
    await waitFor(() => expect(screen.getByRole("status")).toHaveTextContent("Checked: 1 sentence has nothing behind it in your CV or the ad."));
    expect(screen.getByText(/Kubernetes migration/)).toHaveClass("cover-unsupported");
    cleanup();
    render(<CoverWriter source={mockCoverSource(DEFAULT_DIALS)} dials={DEFAULT_DIALS} onDials={() => {}} onRestart={() => {}}
      renderText={(parts) => <p>{parts.map((p) => <span key={p.index}>{p.text}</span>)}</p>} />);
    await waitFor(() => expect(screen.getByRole("status")).toHaveTextContent(/^Checked:/));
    expect(screen.queryByText("Unsupported sentences")).toBeNull();
  });
});
