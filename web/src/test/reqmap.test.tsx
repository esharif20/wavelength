// Cover v7: the Requirement map. One row per theme (axes, then gaps, at most 6), hollow when no sentence carries it,
// its evidence in one line, the ad's own words on a click, and a selection in them steers (after it settles).
import { act, fireEvent, render } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { MAX_ROWS, RequirementMap, rowsOf } from "../components/cover/RequirementMap";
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
});
