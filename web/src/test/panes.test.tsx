import { fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { Panes } from "../components/shell/Panes";
import { clampDock, clampSide, loadSizes, saveSizes } from "../lib/panes";

describe("pane size helpers", () => {
  it("keeps the stage its minimum width and the dock its rows", () => {
    expect(clampSide(900, 300, 1200, 12, 200)).toBe(1200 - 300 - 360 - 24);
    expect(clampSide(50, 300, 1200, 12, 200)).toBe(200);
    expect(clampDock(900, 800, 12)).toBe(800 - 240 - 12);
    expect(clampDock(10, 800, 12)).toBe(120);
  });
  it("round-trips per view and ignores junk", () => {
    saveSizes("jobs", { list: 280, dock: 200 });
    expect(loadSizes("jobs")).toEqual({ list: 280, dock: 200 });
    expect(loadSizes("search")).toEqual({});
    localStorage.setItem("wl.panes.x", JSON.stringify({ list: "wide", details: -4, dock: 150 }));
    expect(loadSizes("x")).toEqual({ dock: 150 });
    saveSizes("jobs", {});
    expect(localStorage.getItem("wl.panes.jobs")).toBeNull();
  });
});

describe("Panes", () => {
  const widths: Record<string, number> = { "a-list": 320, "a-details": 300, "a-dock": 800, "bench": 1400 };
  const heights: Record<string, number> = { "a-dock": 220, "bench": 800 };
  const cls = (el: Element) => el.classList.contains("bench") ? "bench" : [...el.classList].find((c) => c.startsWith("a-")) ?? "";
  beforeEach(() => {
    vi.stubGlobal("innerWidth", 1440);
    Object.defineProperty(HTMLElement.prototype, "offsetWidth", { configurable: true, get() { return widths[cls(this)] ?? 0; } });
    Object.defineProperty(HTMLElement.prototype, "offsetHeight", { configurable: true, get() { return heights[cls(this)] ?? 0; } });
    vi.spyOn(Element.prototype, "getBoundingClientRect").mockImplementation(function (this: Element) {
      const w = widths[cls(this)] ?? 0, h = heights[cls(this)] ?? 0;
      return { left: 0, top: 0, right: w, bottom: h, width: w, height: h, x: 0, y: 0, toJSON() {} } as DOMRect;
    });
    vi.spyOn(window, "getComputedStyle").mockImplementation(((el: Element) => ({
      columnGap: "12px", position: "static", gridTemplateColumns: "320px 700px 300px", getPropertyValue: () => "",
    })) as never);
  });
  afterEach(() => { vi.restoreAllMocks(); vi.unstubAllGlobals(); delete (HTMLElement.prototype as { offsetWidth?: number }).offsetWidth; delete (HTMLElement.prototype as { offsetHeight?: number }).offsetHeight; });

  const setup = () => {
    const r = render(<><main id="main"><div className="bench jobs" data-testid="bench"><section className="a-list" /><section className="a-stage" /><section className="a-details" /><section className="a-dock" /></div></main><Panes view="jobs" /></>);
    return { bench: screen.getByTestId("bench"), r };
  };

  it("adds focusable separators and moves one 16 px per arrow key, saving the size", () => {
    const { bench } = setup();
    const list = screen.getByRole("separator", { name: "Resize list" });
    expect(list).toHaveAttribute("tabindex", "0");
    expect(list).toHaveAttribute("aria-valuenow", "320");
    fireEvent.keyDown(list, { key: "ArrowRight" });
    expect(bench.style.getPropertyValue("--list-w")).toBe("336px");
    expect(loadSizes("jobs").list).toBe(336);
    const dock = screen.getByRole("separator", { name: "Resize dock" });
    fireEvent.keyDown(dock, { key: "ArrowUp" });
    expect(bench.style.getPropertyValue("--dock-h")).toBe("236px");
    const details = screen.getByRole("separator", { name: "Resize details" });
    fireEvent.keyDown(details, { key: "ArrowLeft" });
    expect(bench.style.getPropertyValue("--details-w")).toBe("316px");
  });

  it("never goes under a pane's minimum", () => {
    const { bench } = setup();
    const list = screen.getByRole("separator", { name: "Resize list" });
    for (let i = 0; i < 20; i++) { widths["a-list"] = parseInt(bench.style.getPropertyValue("--list-w") || "320"); fireEvent.keyDown(list, { key: "ArrowLeft" }); }
    expect(bench.style.getPropertyValue("--list-w")).toBe("200px");
    widths["a-list"] = 320;
  });

  it("restores a saved size and a double click resets it", () => {
    saveSizes("jobs", { list: 260 });
    const { bench } = setup();
    expect(bench.style.getPropertyValue("--list-w")).toBe("260px");
    fireEvent.doubleClick(screen.getByRole("separator", { name: "Resize list" }));
    expect(bench.style.getPropertyValue("--list-w")).toBe("");
    expect(loadSizes("jobs")).toEqual({});
  });

  it("has no splitters at phone width", () => {
    vi.stubGlobal("innerWidth", 390);
    setup();
    for (const s of screen.queryAllByRole("separator", { hidden: true })) expect(s).toHaveProperty("hidden", true);
  });
});
