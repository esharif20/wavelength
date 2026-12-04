import { describe, expect, it } from "vitest";
import { placeOf } from "../lib/cover";

describe("placeOf", () => {
  it("never prints a work mode as a place", () => {
    expect(placeOf("Hybrid")).toBe("");
    expect(placeOf("Hybrid; In-Office")).toBe("");
    expect(placeOf("Remote-Friendly (Travel Required)")).toBe("");
    expect(placeOf("Distributed")).toBe("");
    expect(placeOf("London, UK (Hybrid)")).toBe("London, UK");
  });
});
