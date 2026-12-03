import { render } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { useRef } from "react";
import { useFlip } from "./flip";

function List({ ids }: { ids: string[] }) {
  const ref = useRef<HTMLUListElement>(null);
  useFlip(ref, ids.join(","));
  return <ul ref={ref}>{ids.map((id) => <li key={id} data-flip={id}>{id}</li>)}</ul>;
}

describe("useFlip", () => {
  it("animates only rows that moved when the order changes", () => {
    const animate = vi.fn();
    (HTMLElement.prototype as unknown as { animate: unknown }).animate = animate;
    // jsdom has no layout: give each row a top by its index in the current order.
    vi.spyOn(HTMLElement.prototype, "getBoundingClientRect").mockImplementation(function (this: HTMLElement) {
      const i = [...(this.parentElement?.children ?? [])].indexOf(this);
      return { top: i * 40 } as DOMRect;
    });
    const { rerender } = render(<List ids={["a", "b", "c"]} />);
    expect(animate).not.toHaveBeenCalled();
    rerender(<List ids={["c", "a", "b"]} />);
    expect(animate).toHaveBeenCalledTimes(3);
    animate.mockClear();
    rerender(<List ids={["c", "a", "b"]} />);
    expect(animate).not.toHaveBeenCalled();
  });
});
