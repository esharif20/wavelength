import { act, fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { Panel } from "../components/shell/Panel";
import { useAutoTitles } from "../lib/autotip";
import { useSettleOnResize } from "../lib/settle";

describe("Panel drawer", () => {
  it("opens from its handle, closes on Escape and hands focus back to the handle", async () => {
    render(<Panel area="a-details" title="Why" titleId="why-t" drawer="Why"><p>reasons</p></Panel>);
    const handle = screen.getByRole("button", { name: "Why" });
    const panel = screen.getByRole("region", { name: "Why" });
    expect(handle).toHaveAttribute("aria-expanded", "false");
    expect(handle).toHaveAttribute("aria-controls", panel.id);
    fireEvent.click(handle);
    expect(handle).toHaveAttribute("aria-expanded", "true");
    expect(panel).toHaveClass("panel-drawer", "is-open");
    panel.focus();
    vi.useFakeTimers({ toFake: ["requestAnimationFrame"] });
    fireEvent.keyDown(window, { key: "Escape" });
    act(() => { vi.advanceTimersToNextFrame(); });
    vi.useRealTimers();
    expect(handle).toHaveAttribute("aria-expanded", "false");
    expect(panel).not.toHaveClass("is-open");
    expect(document.activeElement).toBe(handle);
  });

  it("is a plain panel without the drawer prop", () => {
    render(<Panel area="a-details" title="Result"><p>x</p></Panel>);
    expect(screen.queryByRole("button", { name: "Result" })).toBeNull();
    expect(screen.getByRole("region", { name: "Result" })).not.toHaveClass("panel-drawer");
  });
});

function Hooks() { useAutoTitles(); useSettleOnResize(); return <span className="cut">Northwind Analytics, Platform Engineer</span>; }

describe("responsive hooks", () => {
  it("titles a cut span on hover and leaves whole text alone", () => {
    render(<Hooks />);
    const el = document.querySelector<HTMLElement>(".cut")!;
    fireEvent.pointerOver(el);
    expect(el.title).toBe("");
    Object.defineProperty(el, "scrollWidth", { configurable: true, value: 300 });
    Object.defineProperty(el, "clientWidth", { configurable: true, value: 120 });
    el.style.textOverflow = "ellipsis";
    fireEvent.pointerOver(el);
    expect(el.title).toBe("Northwind Analytics, Platform Engineer");
  });

  it("holds the fluid sizes during a resize and lets go once still", () => {
    vi.useFakeTimers();
    document.documentElement.style.setProperty("--fs-body", "17px");
    render(<Hooks />);
    document.documentElement.style.removeProperty("--fs-body");
    const css = getComputedStyle;
    const spy = vi.spyOn(window, "getComputedStyle").mockImplementation((el) => {
      const cs = css(el);
      return new Proxy(cs, { get: (t, k) => (k === "getPropertyValue" ? (p: string) => (p === "--fs-body" ? "17px" : t.getPropertyValue(p)) : Reflect.get(t, k)) });
    });
    fireEvent(window, new Event("resize"));
    expect(document.documentElement.style.getPropertyValue("--fs-body")).toBe("17px");
    act(() => { vi.advanceTimersByTime(200); });
    expect(document.documentElement.style.getPropertyValue("--fs-body")).toBe("");
    spy.mockRestore();
    vi.useRealTimers();
  });
});
