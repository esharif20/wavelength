// Cover live 4 item 2: on live the fan showed only the catalogue (tone, warmth, confidence, specificity, pace) though the
// job had two backed requirement axes. The fan opened before /cover/axes answered, and the menu it got then was kept.
// Job axes lead the fan once known, and a fan already open refreshes when they arrive.
import { act, fireEvent, render, waitFor } from "@testing-library/react";
import { beforeAll, describe, expect, it, vi } from "vitest";
import { SpaceshipWriter } from "../components/cover/SpaceshipWriter";
import { simParity, type ParitySources } from "../lib/spaceship/parity";
import type { CoverAxes, Dials } from "../lib/cover";

const LETTER = "I am applying for the Platform role.\n\nIn my last role I ran Go services at scale. I also built tools which automated staining";
const BASE: Dials = { warmth: 0.5, technical: 0.5, length: 0.5 };
// eslint-disable-next-line require-yield
const write = async function* () { throw new Error("no write in this test"); };
const axis = (id: number, label: string) => ({ id, label, source: "requirement", value: 0.3, headroom: 0.7, para: 1, para_value: 0.3, sentences: [1],
  evidence: [{ bullet_id: `b${id}`, text: "Ran Go services." }] });
const READ = { axes: [axis(0, "Confident in Python"), axis(1, "Projects you have")], gaps: [], dead_band: 0.05 } as unknown as CoverAxes;

beforeAll(() => {
  const p = Element.prototype as unknown as Record<string, unknown>;
  p.setPointerCapture ??= () => {};
  p.releasePointerCapture ??= () => {};
  p.hasPointerCapture ??= () => false;
});

const menuOf = (c: HTMLElement) => [...c.querySelectorAll(".sp-hud text")].filter((t) => !t.hasAttribute("data-readout")).map((t) => t.textContent ?? "");

describe("cover live 4: job axes lead the fan", () => {
  it("a fan opened before the job's axes are known shows them first once they arrive", async () => {
    // The look-ahead sends only the catalogue, as the first live calls did.
    const lookahead = vi.fn(async () => ({ phrases: [], dims: [{ name: "tone", options: ["formal", "plain"], source: "catalogue" as const }] }));
    const parity: ParitySources = { ...simParity, lookahead };
    let answer: (a: CoverAxes) => void = () => {};
    const axes = vi.fn(() => new Promise<CoverAxes>((ok) => { answer = ok; }));
    const { container } = render(<SpaceshipWriter write={write} base={BASE} initial={LETTER} parity={parity} axes={axes} />);
    const knob = await waitFor(() => container.querySelector<HTMLButtonElement>(".sp-main")!);
    await waitFor(() => expect(axes).toHaveBeenCalled());
    fireEvent.pointerDown(knob, { pointerId: 1, clientX: 10, clientY: 10, pageX: 10, pageY: 10 });
    fireEvent.pointerUp(knob, { pointerId: 1, clientX: 10, clientY: 10, pageX: 10, pageY: 10 });
    fireEvent.pointerDown(knob, { pointerId: 1, clientX: 10, clientY: 10, pageX: 10, pageY: 10 });
    await act(async () => { await new Promise((r) => setTimeout(r, 700)); });
    const future = await waitFor(() => container.querySelector<HTMLElement>(".knob.future")!);
    await waitFor(() => expect(future.hasAttribute("data-loading")).toBe(false));
    await waitFor(() => expect(menuOf(container)[0]).toMatch(/^tone/));
    expect(menuOf(container).some((m) => m.startsWith("emphasis"))).toBe(false);
    // The axes answer while the fan is open: it is redrawn with the job's axis first, tagged.
    await act(async () => { answer(READ); await new Promise((r) => setTimeout(r, 50)); });
    await waitFor(() => expect(menuOf(container)[0]).toBe("emphasis from the ad"));
    expect(menuOf(container)).toContain("tone");
  });
});
