// Cover v6: the fan's spokes. The knob's rest snaps to a sentence boundary; the hold that opens the fan asks for the
// rest of that paragraph's continuations, once.
import { fireEvent, render, waitFor } from "@testing-library/react";
import { beforeAll, describe, expect, it, vi } from "vitest";
import { SpaceshipWriter } from "../components/cover/SpaceshipWriter";
import type { Dials } from "../lib/cover";
import { restAt, spokeKey, withSpoke } from "../lib/coverspokes";
import { spokesOf } from "../lib/coverstream";

const LETTER = "I am applying for the Platform role.\n\nIn my last role I ran Go services. I would like a chat.\n\nBest wishes.";
const BASE: Dials = { warmth: 0.5, technical: 0.5, length: 0.5 };
beforeAll(() => {
  const p = Element.prototype as unknown as Record<string, unknown>;
  p.setPointerCapture ??= () => {};
  p.releasePointerCapture ??= () => {};
  p.hasPointerCapture ??= () => false;
});

describe("cover v6 spokes", () => {
  it("snaps the knob back to a sentence boundary and spans the rest of its paragraph", () => {
    const mid = LETTER.indexOf("I would") + 3; // inside the second sentence of paragraph 2
    const r = restAt(LETTER, mid)!;
    expect(LETTER.slice(0, r.start).endsWith("ran Go services. ")).toBe(true);
    expect(LETTER.slice(r.start, r.end)).toBe("I would like a chat.");
    expect(withSpoke(LETTER, r, "I also built a scheduler.")).toBe(LETTER.replace("I would like a chat.", "I also built a scheduler."));
    // At a paragraph's start the rest is the whole paragraph; at the very start nothing is kept, so no spokes.
    const p2 = LETTER.indexOf("In my");
    expect(LETTER.slice(restAt(LETTER, p2 + 2)!.start, restAt(LETTER, p2 + 2)!.end)).toBe("In my last role I ran Go services. I would like a chat.");
    expect(restAt(LETTER, 3)).toBeNull();
    expect(spokeKey(LETTER, r)).not.toBe(spokeKey(LETTER + " x", r));
  });

  it("reads spokes defensively", () => {
    expect(spokesOf([{ id: "b1", kind: "cv", label: "Go services", text: "x", values: { 0: 0.2, 1: "no" } }, { id: 3 }, { id: "b2", label: "y", text: "" }]))
      .toEqual([{ id: "b1", kind: "cv", label: "Go services", text: "x", values: { 0: 0.2 } }]);
  });

  it("asks nothing on rest; the hold that opens the fan asks once", async () => {
    const spokes = vi.fn(async () => ({ spokes: [{ id: "b2", kind: "cv" as const, label: "Go scheduler", text: "I also built a Go scheduler.", values: {} }], best: "b2" }));
    // eslint-disable-next-line require-yield
    const write = async function* () { throw new Error("no write in this test"); };
    const { container } = render(<SpaceshipWriter write={write} base={BASE} initial={LETTER} spokes={spokes} />);
    // The knob opens at the end, where there is no text ahead: back a few words, into the second paragraph.
    const knob = await waitFor(() => container.querySelector<HTMLButtonElement>(".sp-main")!);
    knob.focus();
    for (let i = 0; i < 6; i++) fireEvent.keyDown(knob, { key: "ArrowLeft" });
    await new Promise((r) => setTimeout(r, 1200));
    expect(spokes).not.toHaveBeenCalled(); // spaceship-parity §5 step 0: never on a rest
    fireEvent.pointerDown(knob, { pointerId: 1, clientX: 10, clientY: 10, pageX: 10, pageY: 10 });
    await waitFor(() => expect(spokes).toHaveBeenCalledTimes(1), { timeout: 3000 });
    const [, before, rest, after] = spokes.mock.calls[0] as unknown as [Dials, string, string, string];
    expect(before + rest + after).toBe(LETTER);
    expect(before.trim().length).toBeGreaterThan(0);
    await new Promise((r) => setTimeout(r, 900));
    expect(spokes).toHaveBeenCalledTimes(1);
  });
});

describe("cover v6 spokes request", () => {
  it("sends the kept text, the rest of the paragraph and what follows", async () => {
    const { coverEditSource } = await import("../lib/coverstream");
    let sent: Record<string, unknown> = {};
    const open = async (_p: string, _s: AbortSignal, body?: unknown) => {
      sent = body as Record<string, unknown>;
      return new Response('event: done\ndata: {"spokes":[],"best":null}\n\n').body!;
    };
    for await (const e of coverEditSource(open as never, "ev1", BASE, { mode: "spokes", from: "Kept. ", para: "Rest.", after: "\n\nNext." }, new AbortController().signal)) void e;
    expect(sent).toMatchObject({ mode: "spokes", from: "Kept. ", para: "Rest.", after: "\n\nNext." });
  });
});

describe("cover v6 spokes at the end", () => {
  it("asks nothing when the knob is at the letter's end", async () => {
    const spokes = vi.fn(async () => ({ spokes: [] }));
    // eslint-disable-next-line require-yield
    const write = async function* () { throw new Error("no write in this test"); };
    const { container } = render(<SpaceshipWriter write={write} base={BASE} initial={LETTER} spokes={spokes} />);
    await waitFor(() => expect(container.querySelector(".sp-main")).not.toBeNull());
    await new Promise((r) => setTimeout(r, 1200));
    expect(spokes).not.toHaveBeenCalled();
  });
});
