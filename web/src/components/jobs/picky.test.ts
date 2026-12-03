import { dialToK, kToDial, perDay, pickOf } from "./picky";

describe("How picky as a rank", () => {
  it("reads 0 or missing as the default 60 and keeps -1 (manual)", () => {
    expect(pickOf(0)).toBe(60);
    expect(pickOf(undefined)).toBe(60);
    expect(pickOf(-1)).toBe(-1);
    expect(pickOf(20)).toBe(20);
  });
  it("maps k to the dial and back, Broad = 500 and Picky = 1", () => {
    for (const k of [1, 5, 20, 60, 150, 500]) expect(dialToK(kToDial(k))).toBe(k);
    expect(dialToK(0)).toBe(500);
    expect(dialToK(1)).toBe(1);
  });
  it("says k a month as a daily rate", () => {
    expect(perDay(60)).toBe("about 2 a day");
    expect(perDay(45)).toBe("about 1.5 a day");
    expect(perDay(500)).toBe("about 17 a day");
    expect(perDay(10)).toBe("about 1 every 3 days");
    expect(perDay(30)).toBe("about 1 a day");
  });
});
