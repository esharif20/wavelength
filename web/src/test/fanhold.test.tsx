// Owner 03:50: a hold always opens the fan. One press held still (no double press); with no spokes yet it says it is
// finding them and fills in when they arrive; with none to offer it says why. The knob may sit mid-sentence at the end.
import { act, fireEvent, render, waitFor } from "@testing-library/react";
import { beforeAll, describe, expect, it, vi } from "vitest";
import { SpaceshipWriter } from "../components/cover/SpaceshipWriter";
import type { Dials } from "../lib/cover";

// The letter stopped mid-sentence: the knob is at its end.
const LETTER = "I am applying for the Platform role.\n\nIn my last role I ran Go services at scale. I also built tools which automated staining";
const BASE: Dials = { warmth: 0.5, technical: 0.5, length: 0.5 };
// eslint-disable-next-line require-yield
const write = async function* () { throw new Error("no write in this test"); };
const hudText = (c: HTMLElement) => [...c.querySelectorAll(".sp-hud text")].map((t) => t.textContent).join(" | ");

async function hold(c: HTMLElement) {
  const knob = await waitFor(() => c.querySelector<HTMLButtonElement>(".sp-main")!);
  await act(async () => { await new Promise((r) => setTimeout(r, 900)); }); // the knob rests; no spokes asked yet at the end? either way
  fireEvent.pointerDown(knob, { pointerId: 1, clientX: 10, clientY: 10, pageX: 10, pageY: 10 });
  await act(async () => { await new Promise((r) => setTimeout(r, 700)); }); // 100 ms still + 400 ms sweep
}

// jsdom has no pointer capture: the knob the hold spawns takes the pointer with it.
beforeAll(() => {
  const p = Element.prototype as unknown as Record<string, unknown>;
  p.setPointerCapture ??= () => {};
  p.releasePointerCapture ??= () => {};
  p.hasPointerCapture ??= () => false;
});

describe("owner 03:50: hold opens the fan", () => {
  it("one press held still at the end, mid-sentence: finding, then the spokes", async () => {
    let answer!: (v: unknown) => void;
    const spokes = vi.fn(() => new Promise((r) => { answer = r; })) as never;
    const { container } = render(<SpaceshipWriter write={write} base={BASE} initial={LETTER} spokes={spokes} />);
    await hold(container);
    await waitFor(() => expect(hudText(container)).toMatch(/Finding spokes…|Go scheduler/));
    const [, before, rest] = (spokes as unknown as { mock: { calls: string[][] } }).mock.calls.at(-1)!.slice(0, 3) as never as [unknown, string, string];
    expect(before.endsWith("at scale. ")).toBe(true); // snapped to the last sentence boundary
    expect(rest).toBe("I also built tools which automated staining");
    await act(async () => { answer({ spokes: [{ id: "b2", kind: "cv", label: "Go scheduler", text: "I also built a Go scheduler.", values: {} }], best: "b2" }); });
    await waitFor(() => expect(hudText(container)).toMatch(/Go scheduler/));
  });

  it("with nothing to bring in, the fan says so in one line", async () => {
    const spokes = vi.fn(async () => ({ spokes: [], refused: "nothing new to bring in" }));
    const { container } = render(<SpaceshipWriter write={write} base={BASE} initial={LETTER} spokes={spokes} />);
    await hold(container);
    await waitFor(() => expect(hudText(container)).toMatch(/Nothing new to bring in here: add a gap answer/));
  });

  it("cover v7: the owner's own highlights are spokes too", async () => {
    const { saveEmphases } = await import("../lib/coveremphasis");
    saveEmphases("fan-own", [{ id: "e1", span: "Go services at scale", gist: "g", source: "letter", strength: 1, pinned: false, revs: 0 }]);
    const spokes = vi.fn(async () => ({ spokes: [{ id: "b2", kind: "cv" as const, label: "Go scheduler", text: "I also built a Go scheduler.", values: {} }], best: "b2" }));
    const { container } = render(<SpaceshipWriter write={write} base={BASE} initial={LETTER} spokes={spokes} filename="fan-own" />);
    await hold(container);
    await waitFor(() => expect(hudText(container)).toMatch(/More: Go services at/));
  });
});
