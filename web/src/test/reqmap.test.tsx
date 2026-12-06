// Cover v7: the Requirement map. One row per theme (axes, then gaps, at most 6), hollow when no sentence carries it,
// its evidence in one line, the ad's own words on a click, and a selection in them steers (after it settles).
import { act, fireEvent, render } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { layoutRows, MAX_ROWS, RequirementMap, rowsOf } from "../components/cover/RequirementMap";
import type { CoverAxes } from "../lib/cover";

const DATA: CoverAxes = {
  dead_band: 0.05,
  axes: [
    { id: 0, label: "Feature stores", source: "requirement", value: 0.6, headroom: 0.4, para: 1, para_value: 0.5, evidence: [{ bullet_id: "b1", text: "Built a feature store in Go" }],
      text: "Experience building and running feature stores", covers: ["I built a feature store in Go."] },
    { id: 1, label: "Kubernetes", source: "requirement", value: 0.1, headroom: 0.9, para: 1, para_value: 0.1, evidence: [{ bullet_id: "b2", text: "Ran Kubernetes" }], text: "Kubernetes in production", covers: [] },
  ],
  gaps: [{ id: 2, label: "Kotlin", text: "Kotlin for Android" }],
};

describe("cover v7: the Requirement map", () => {
  it("rows: axes then gaps, at most six; gaps and uncovered themes are hollow", () => {
    const rows = rowsOf(DATA);
    expect(rows.map((r) => r.label)).toEqual(["Feature stores", "Kubernetes", "Kotlin"]);
    expect(rows[2].gap).toBe(true);
    const many: CoverAxes = { ...DATA, gaps: Array.from({ length: 9 }, (_, i) => ({ id: 10 + i, label: `g${i}` })) };
    expect(rowsOf(many)).toHaveLength(MAX_ROWS);
    const { container } = render(<RequirementMap data={DATA} textEl={() => null} layer={() => null} version="1" deltas={{ 0: 0.01 }} />);
    expect([...container.querySelectorAll(".rm-row")].map((r) => r.hasAttribute("data-hollow"))).toEqual([false, true, true]);
    expect(container.textContent).toContain("from your CV: Built a feature store in Go");
    expect(container.textContent).toContain("gap: ask me");
    expect(container.querySelector(".rm-same")?.textContent).toBe("same"); // a 0.01 move is inside the dead band
  });

  it("a click shows the ad's own words; selecting in them steers once settled", async () => {
    const onSteer = vi.fn();
    const { container, getByText } = render(<RequirementMap data={DATA} textEl={() => null} layer={() => null} version="1" deltas={{}} onSteer={onSteer} />);
    fireEvent.click(getByText("Feature stores"));
    const ad = container.querySelector<HTMLElement>(".rm-ad")!;
    expect(ad.textContent).toBe("Experience building and running feature stores");
    const r = document.createRange();
    r.setStart(ad.firstChild!, 11); r.setEnd(ad.firstChild!, 46);
    getSelection()!.removeAllRanges(); getSelection()!.addRange(r);
    fireEvent.mouseUp(ad);
    expect(onSteer).not.toHaveBeenCalled();
    await act(async () => { await new Promise((x) => setTimeout(x, 300)); });
    expect(onSteer).toHaveBeenCalledWith("building and running feature stores", "I built a feature store in Go.");
  });

  it("the Why here pin shows the research hook; selecting in it steers as research", async () => {
    const onSteer = vi.fn();
    const data = { ...DATA, why_here: { text: "Acme competes with Feast by running fully self-hosted." } };
    const { getByTestId } = render(<RequirementMap data={data} textEl={() => null} layer={() => null} version="1" deltas={{}} onSteer={onSteer} />);
    const pin = getByTestId("why-here").querySelector<HTMLElement>(".rm-pin-t")!;
    expect(pin.textContent).toBe(data.why_here.text);
    const r = document.createRange();
    r.setStart(pin.firstChild!, 28); r.setEnd(pin.firstChild!, 53);
    getSelection()!.removeAllRanges(); getSelection()!.addRange(r);
    fireEvent.mouseUp(pin);
    await act(async () => { await new Promise((x) => setTimeout(x, 300)); });
    expect(onSteer).toHaveBeenCalledWith("running fully self-hosted", undefined, "research");
  });

  // Owner 10:40: rows stacked at the top and their links ran to sentences far below the fold.
  it("places rows level with their sentences in view; off-screen ones become edge markers; links only to what is seen", () => {
    const geo = [
      { id: 0, spans: [{ top: 100, bottom: 140, y: 130 }, { top: 2000, bottom: 2040, y: 2030 }] }, // one in view, one far below
      { id: 1, spans: [{ top: -900 + 0, bottom: -860, y: -870 }] }, // above the view
      { id: 2, spans: [{ top: 5000, bottom: 5040, y: 5030 }] }, // below the view
      { id: 3, spans: [{ top: 300, bottom: 320, y: 310 }] },
      { id: 4, spans: [] }, // hollow
    ];
    const { rowsAt, links } = layoutRows(geo, 0, 0, 800);
    expect(rowsAt.get(0)).toEqual({ top: 98 }); // level with its sentence (2 px above its first line)
    expect(rowsAt.get(3)).toEqual({ top: 298 });
    expect(rowsAt.get(1)).toEqual({ top: 0, edge: "up" });
    expect(rowsAt.get(2)!.edge).toBe("down");
    expect(rowsAt.get(2)!.top).toBeLessThan(800);
    expect(links.get(0)).toEqual([{ y: 130, rowTop: 98 }]); // never to the sentence 2000 px below
    expect(links.has(1) || links.has(2)).toBe(false);
    expect(rowsAt.get(4)!.top).toBeGreaterThan(298); // hollow rows after the placed ones
    // Scrolled so the first sentence is above and the far one is in view: the row follows it.
    const later = layoutRows(geo, -1800, 0, 800);
    expect(later.rowsAt.get(0)).toEqual({ top: 198 });
    expect(later.links.get(0)).toEqual([{ y: 2030, rowTop: 198 }]);
  });

  // Lead review (cover feel 2): with an empty body the "Why here" pin overlapped the rows: they stood at fixed 48 px
  // steps from the top. They are laid out from measured heights: below the pin as it is, each below the one before.
  it("an empty letter: rows start below the pin's measured height and stack by their own heights", () => {
    const data = { ...DATA, why_here: { text: "Acme competes with Feast by running fully self-hosted, and its platform team is small." } };
    const heights: Record<string, number> = { "rm-pin": 130, "rm-row": 70 };
    const had = Object.getOwnPropertyDescriptor(HTMLElement.prototype, "offsetHeight")!;
    Object.defineProperty(HTMLElement.prototype, "offsetHeight", { configurable: true, get() { return heights[(this as HTMLElement).className.split(" ")[0]] ?? 0; } });
    const empty = document.createElement("div");
    try {
      const { container } = render(<RequirementMap data={data} textEl={() => empty} layer={() => null} version="1" deltas={{}} />);
      const tops = [...container.querySelectorAll<HTMLElement>(".rm-row")].map((r) => Number(/translateY\((-?[\d.]+)px\)/.exec(r.style.transform)?.[1]));
      expect(tops[0]).toBeGreaterThanOrEqual(130);
      for (let i = 1; i < tops.length; i++) expect(tops[i] - tops[i - 1]).toBeGreaterThanOrEqual(70);
    } finally {
      Object.defineProperty(HTMLElement.prototype, "offsetHeight", had);
    }
  });

  it("rows placed by their sentences keep clear of a taller row above", () => {
    const geo = [{ id: 0, spans: [{ top: 100, bottom: 120, y: 110 }] }, { id: 1, spans: [{ top: 120, bottom: 140, y: 130 }] }, { id: 2, spans: [] }];
    const { rowsAt } = layoutRows(geo, 0, 0, 800, 0, new Map([[0, 90], [1, 30]]));
    expect(rowsAt.get(1)!.top - rowsAt.get(0)!.top).toBeGreaterThanOrEqual(90);
    expect(rowsAt.get(2)!.top - rowsAt.get(1)!.top).toBeGreaterThanOrEqual(48);
  });
});

