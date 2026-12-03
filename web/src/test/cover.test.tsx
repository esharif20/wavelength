import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { useMemo, useState } from "react";
import { CoverWriter } from "../components/cover/CoverWriter";
import { coverReducer, DEFAULT_DIALS, finishedCount, initialCover, mockCoverSource, sentences, toTex, type CoverEvent, type Dials } from "../lib/cover";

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
    await waitFor(() => expect(screen.getByRole("status")).toHaveTextContent("Done"));
    const u = screen.getByText(/Kubernetes migration/);
    expect(u.tagName).toBe("U");
    expect(u).toHaveAttribute("title", "No CV bullet mentions Kubernetes");
    expect(screen.getByText("Sentence 4: No CV bullet mentions Kubernetes")).toBeInTheDocument();
  });
  it("lights the CV bullet each sentence draws on and softly flags sentences with none (JR-68b)", async () => {
    render(<Harness log={[]} />);
    await waitFor(() => expect(screen.getByRole("status")).toHaveTextContent("Done"));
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
    await waitFor(() => expect(screen.getByRole("status")).toHaveTextContent("Done"));
    const length = screen.getByLabelText(/Length/);
    // jsdom does not move a range on arrow keys, so set the value as the browser would, then release the key.
    fireEvent.change(length, { target: { value: "0.95" } });
    fireEvent.keyUp(length, { key: "ArrowLeft" });
    expect(log).toHaveLength(1);
    expect(log[0][0]).toBe(4);
    expect(log[0][1].length).toBeCloseTo(0.95);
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
    await screen.findByText("Done");
    await screen.findByText("Backend Engineer, Acme");
    const r = await axe.run(container, { rules: { "color-contrast": { enabled: false } } });
    expect(r.violations.map((v) => `${v.id}: ${v.nodes[0].html}`)).toEqual([]);
  });
});
