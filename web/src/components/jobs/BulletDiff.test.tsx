import { render } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { BulletDiff, wordDiff } from "./BulletDiff";

describe("bullet diff", () => {
  it("marks removed and added words, ignoring case and punctuation", () => {
    expect(wordDiff("Built a Go service, cutting errors", "Built a Python service cutting errors by 35%")).toEqual([
      { text: "Built a", kind: "same" }, { text: "Go", kind: "del" }, { text: "Python", kind: "ins" },
      { text: "service cutting errors", kind: "same" }, { text: "by 35%", kind: "ins" },
    ]);
  });
  it("strikes the old words and underlines the new, and reads the new text to screen readers", () => {
    const { container } = render(<BulletDiff from="Wrote unit tests" to="Wrote 40 unit tests" />);
    expect(container.querySelector("ins")?.textContent).toBe("40");
    expect(container.querySelector("del")).toBeNull();
    expect(container.querySelector(".sr-only")?.textContent).toBe("Wrote 40 unit tests");
  });
});
