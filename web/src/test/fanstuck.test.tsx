// Owner 12:05Z live: the hold fan sat on "Finding spokes…" while every spokes call returned four. The knob's rest
// timer fired while the fan was open and a spoke was previewed: it asked again for the previewed text, which replaced
// the fan's pending call (its answer was dropped) and stacked previews into the letter. An open fan never re-asks.
import { act, fireEvent, render, waitFor } from "@testing-library/react";
import { beforeAll, describe, expect, it, vi } from "vitest";
import { SpaceshipWriter } from "../components/cover/SpaceshipWriter";
import type { Dials } from "../lib/cover";

const LETTER = "I am applying for the Platform role.\n\nIn my last role I ran Go services at scale. I created a scheduler for batch jobs. I would like a chat.";
const BASE: Dials = { warmth: 0.5, technical: 0.5, length: 0.5 };
// eslint-disable-next-line require-yield
const write = async function* () { throw new Error("no write in this test"); };
const wait = (ms: number) => act(async () => { await new Promise((r) => setTimeout(r, ms)); });
beforeAll(() => {
  const p = Element.prototype as unknown as Record<string, unknown>;
  p.setPointerCapture ??= () => {};
  p.releasePointerCapture ??= () => {};
  (document as unknown as Record<string, unknown>).elementFromPoint ??= () => null;
  p.hasPointerCapture = () => true; // the spawned knob holds the pointer while carried
});

describe("owner 12:05: the fan keeps its spokes while it is open", () => {
  it("a rest timer that fires during a preview asks nothing", async () => {
    const spokes = vi.fn(async (_d: Dials, _before: string, rest: string) => (await new Promise((r) => setTimeout(r, 900)), {
      spokes: [{ id: "b2", kind: "cv" as const, label: "Go scheduler", text: `I also built a Go scheduler. ${rest}`, values: {} }], best: "b2" }));
    const { container } = render(<SpaceshipWriter write={write} base={BASE} initial={LETTER} spokes={spokes} />);
    const knob = await waitFor(() => container.querySelector<HTMLButtonElement>(".sp-main")!);
    knob.focus();
    for (let i = 0; i < 5; i++) fireEvent.keyDown(knob, { key: "ArrowLeft" }); // mid-sentence in the last paragraph
    await wait(50); // the rest timer (600 ms) is running when the owner presses
    fireEvent.pointerDown(knob, { pointerId: 1, clientX: 10, clientY: 10, pageX: 10, pageY: 10 });
    await wait(600);
    // Carry the fan's knob out toward its one spoke: it is previewed in the letter.
    const fut = () => container.querySelector<HTMLElement>(".knob.future")!;
    for (let i = 1; i <= 6; i++) { fireEvent.pointerMove(fut(), { pointerId: 1, clientX: 10, clientY: 10 + i * 9, pageX: 10, pageY: 10 + i * 9 }); await wait(20); }
    await waitFor(() => expect(container.querySelector(".sp-text")?.textContent).toMatch(/Go scheduler/), { timeout: 2000 });
    await wait(1200);
    // One call, for the letter as written; never one for the previewed text.
    for (const c of spokes.mock.calls) expect(c[2]).not.toMatch(/Go scheduler/);
    expect(spokes).toHaveBeenCalledTimes(1);
  });

  it("10:40 visual 1: while finding, the fan says so once, in plain text", async () => {
    const spokes = vi.fn(async () => (await new Promise((r) => setTimeout(r, 3000)), { spokes: [] }));
    const { container } = render(<SpaceshipWriter write={write} base={BASE} initial={LETTER} spokes={spokes} />);
    const knob = await waitFor(() => container.querySelector<HTMLButtonElement>(".sp-main")!);
    knob.focus();
    for (let i = 0; i < 5; i++) fireEvent.keyDown(knob, { key: "ArrowLeft" });
    await wait(50);
    fireEvent.pointerDown(knob, { pointerId: 1, clientX: 10, clientY: 10, pageX: 10, pageY: 10 });
    await wait(1500);
    const fut = () => container.querySelector<HTMLElement>(".knob.future")!;
    for (let i = 1; i <= 6; i++) { fireEvent.pointerMove(fut(), { pointerId: 1, clientX: 10, clientY: 10 + i * 9, pageX: 10, pageY: 10 + i * 9 }); await wait(20); }
    const texts = [...container.querySelectorAll(".sp-hud text")].map((t) => t.textContent ?? "");
    expect(texts.filter((t) => t.includes("Finding spokes")).length).toBe(1);
    expect(container.querySelector(".sp-hud rect[data-plate]")).toBeNull();
  });
});
