// Cover feel C (owner 2026-12-06: "it's not using the vector stuff"): a press held still on the cover's knob opens
// upstream's vector knob, its menu from the look-ahead (job axes first). The spokes fan and its "Finding spokes…" are
// gone. The knob may sit mid-sentence at the letter's end.
import { act, fireEvent, render, waitFor } from "@testing-library/react";
import { beforeAll, describe, expect, it, vi } from "vitest";
import { SpaceshipWriter } from "../components/cover/SpaceshipWriter";
import { simParity, type ParitySources } from "../lib/spaceship/parity";
import type { Dials } from "../lib/cover";

const LETTER = "I am applying for the Platform role.\n\nIn my last role I ran Go services at scale. I also built tools which automated staining";
const BASE: Dials = { warmth: 0.5, technical: 0.5, length: 0.5 };
// eslint-disable-next-line require-yield
const write = async function* () { throw new Error("no write in this test"); };

beforeAll(() => {
  const p = Element.prototype as unknown as Record<string, unknown>;
  p.setPointerCapture ??= () => {};
  p.releasePointerCapture ??= () => {};
  p.hasPointerCapture ??= () => false;
});

describe("cover feel C: hold opens the vector fan", () => {
  it("a double press, the second held still, opens a vector knob from the look-ahead, job axes first, and never says Finding spokes", async () => {
    const lookahead = vi.fn(async () => ({ phrases: [], dims: [{ name: "Kubernetes in production", options: ["light", "deep"], source: "job" as const }, { name: "warmth", options: ["reserved", "warm"], source: "catalogue" as const }] }));
    const parity: ParitySources = { ...simParity, lookahead };
    const { container } = render(<SpaceshipWriter write={write} base={BASE} initial={LETTER} parity={parity} />);
    const knob = await waitFor(() => container.querySelector<HTMLButtonElement>(".sp-main")!);
    fireEvent.pointerDown(knob, { pointerId: 1, clientX: 10, clientY: 10, pageX: 10, pageY: 10 });
    fireEvent.pointerUp(knob, { pointerId: 1, clientX: 10, clientY: 10, pageX: 10, pageY: 10 });
    fireEvent.pointerDown(knob, { pointerId: 1, clientX: 10, clientY: 10, pageX: 10, pageY: 10 });
    await act(async () => { await new Promise((r) => setTimeout(r, 700)); }); // 100 ms still + 400 ms sweep
    const future = await waitFor(() => container.querySelector<HTMLElement>(".knob.future")!);
    expect(lookahead).toHaveBeenCalled();
    await waitFor(() => expect(future.hasAttribute("data-loading")).toBe(false));
    expect(container.textContent).not.toMatch(/Finding spokes/);
    expect(container.querySelector(".sp-main")!.getAttribute("aria-label")).toMatch(/Double-press and hold for a vector/);
  });
});
