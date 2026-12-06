import { describe, expect, it } from "vitest";
import { draftBlocked } from "../lib/tailorv2";

describe("draftBlocked", () => {
  it("says a draft that only repeats the bullet has nothing to change", () => {
    const why = draftBlocked({ ok: false, claim_ok: false, new_tokens: [], reasons: ["unchanged"] });
    expect(why).toMatch(/nothing in this bullet speaks to that requirement/);
  });
  it("says a bullet that already leads with the requirement already covers it", () => {
    expect(draftBlocked({ ok: false, claim_ok: null, new_tokens: [], reasons: ["already_covers"] })).toMatch(/already leads with what that requirement asks/);
  });
  it("still names what a refused draft adds", () => {
    expect(draftBlocked({ ok: false, claim_ok: false, new_tokens: ["Zorblax"], reasons: ["new_name:Zorblax"] })).toMatch(/adds Zorblax/);
  });
  it("lets a checked draft through", () => {
    expect(draftBlocked({ ok: true, claim_ok: true, new_tokens: [], reasons: [] })).toBeNull();
  });
});
