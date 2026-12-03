import { describe, expect, it, vi } from "vitest";
import { render } from "@testing-library/react";
import { useRef } from "react";
import { useFlip } from "./flip";

// jsdom has no layout: each row's slot is its index × 40 px (offsetTop), and a running slide reports its current
// offset through the computed transform, as a browser does mid-animation.
function List({ ids }: { ids: string[] }) {
  const ref = useRef<HTMLUListElement>(null);
  useFlip(ref, ids.join(","));
  return <ul ref={ref}>{ids.map((id, i) => <li key={id} data-flip={id} data-slot={i}>{id}</li>)}</ul>;
}

describe("useFlip (lag trace: rank changes slide, transform only)", () => {
  const anims: { el: HTMLElement; frames: Keyframe[] }[] = [];
  const midway = new Map<string, number>();
  const cancelled: string[] = [];
  Object.defineProperty(HTMLElement.prototype, "offsetTop", { configurable: true, get(this: HTMLElement) { return Number(this.dataset.slot ?? 0) * 40; } });
  HTMLElement.prototype.animate = vi.fn(function (this: HTMLElement, frames: Keyframe[]) { anims.push({ el: this, frames }); return {} as Animation; }) as never;
  (HTMLElement.prototype as unknown as { getAnimations(): unknown[] }).getAnimations = function (this: HTMLElement) {
    return midway.has(this.dataset.flip!) ? [{ cancel: () => cancelled.push(this.dataset.flip!) }] : [];
  };
  const real = window.getComputedStyle;
  window.getComputedStyle = ((el: Element) => ({ ...real(el), transform: midway.has((el as HTMLElement).dataset.flip!) ? `matrix(1, 0, 0, 1, 0, ${midway.get((el as HTMLElement).dataset.flip!)})` : "none" })) as never;

  it("slides moved rows from where they were, fades in rows that join, and picks up a slide mid-flight", () => {
    const { rerender } = render(<List ids={["a", "b", "c"]} />);
    expect(anims).toHaveLength(0); // nothing moves on first paint
    rerender(<List ids={["b", "a", "c"]} />);
    const t = (id: string) => anims.filter((x) => x.el.dataset.flip === id).at(-1)?.frames[0].transform;
    expect(t("a")).toBe("translateY(-40px)"); // was at 0, now at 40
    expect(t("b")).toBe("translateY(40px)");
    expect(anims.some((x) => x.el.dataset.flip === "c")).toBe(false);
    expect(anims.every((x) => Object.keys(x.frames[0]).every((k) => k === "transform" || k === "opacity"))).toBe(true);

    // Mid-flight: "a" is still drawn 25 px above its slot (40) when the order changes again.
    anims.length = 0; midway.set("a", -25);
    rerender(<List ids={["a", "b", "c", "d"]} />);
    expect(cancelled).toContain("a");
    // It was seen at 40 - 25 = 15 and its slot is now 0: it slides from +15, not from its old slot.
    expect(t("a")).toBe("translateY(15px)");
    expect(anims.find((x) => x.el.dataset.flip === "d")?.frames[0]).toEqual({ opacity: 0 });
  });

  it("animates only rows that moved when the order changes, and nothing when it does not (the earlier test, kept)", () => {
    anims.length = 0; midway.clear();
    const { rerender } = render(<List ids={["a", "b", "c"]} />);
    expect(anims).toHaveLength(0);
    rerender(<List ids={["c", "a", "b"]} />);
    expect(anims).toHaveLength(3);
    anims.length = 0;
    rerender(<List ids={["c", "a", "b"]} />);
    expect(anims).toHaveLength(0);
  });
});
