import { describe, expect, it } from "vitest";
import { pinOpen, type Pin } from "./pin";

describe("pinOpen", () => {
  it("follows the natural pick when nothing is dragged", () => {
    expect(pinOpen({ id: "a" }, false, undefined, "b")).toEqual({ id: "b", sel: undefined });
  });
  it("keeps the job open when the drag began while the drag reorders the list", () => {
    let p: Pin = pinOpen({ id: null }, false, undefined, "a");
    p = pinOpen(p, true, undefined, "a");
    p = pinOpen(p, true, undefined, "b");
    expect(p.id).toBe("a");
    expect(pinOpen(p, false, undefined, "b").id).toBe("b");
  });
  it("opens the job the owner clicks even while steering", () => {
    const p = pinOpen({ id: "a", sel: undefined }, true, "c", "c");
    expect(p).toEqual({ id: "c", sel: "c" });
  });
});
