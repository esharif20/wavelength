// Cover feel D (brief cover-feel-1206): a saved letter opened with a "Version 1" line and its first sentence twice. The
// web read the stored text as it was; it is now tidied as the tailor serves it. Fictional text.
import { describe, expect, it } from "vitest";
import { near, norm, tidyLetter } from "../lib/lettertidy";
import { normTailoring } from "../lib/jobsapi";
import type { Tailoring } from "../lib/jobtypes";

const FIRST = "I developed a shipment tracker for Larkspur Freight that cut late deliveries by 12%.";

describe("tidyLetter", () => {
  it("drops label lines, notes about the draft and a repeated sentence", () => {
    const saved = `Version 1\n\n${FIRST} ${FIRST.replace("developed", "built")}\n\nThis draft keeps every fact.\n\nParagraph 2: Why this company\nI would welcome a conversation.`;
    expect(tidyLetter(saved)).toBe(`${FIRST}\n\nI would welcome a conversation.`);
  });
  it("drops a repeat across a paragraph break and keeps a clean letter as it is", () => {
    expect(tidyLetter(`${FIRST}\n\n${FIRST}\n\nI would welcome a conversation.`)).toBe(`${FIRST}\n\nI would welcome a conversation.`);
    const clean = `${FIRST}\n\nOpening a new depot in Leeds was my first project.\n\nI would welcome a conversation.`;
    expect(tidyLetter(clean)).toBe(clean);
  });
  it("drops a near repeat anywhere in the letter, a new lead-in or not", () => {
    const first = "In my last role I built a self-hosted shipment tracker for Larkspur Freight that cut late deliveries by 12%.";
    const later = "Earlier on, I built a self-hosted shipment tracker for Larkspur Freight that cut late deliveries by 12%.";
    expect(tidyLetter(`${first} I led the routing team.\n\nI wrote the depot scheduler in Go.\n\n${later} I would welcome a conversation.`))
      .toBe(`${first} I led the routing team.\n\nI wrote the depot scheduler in Go.\n\nI would welcome a conversation.`);
  });
  it("judges only sentences long enough", () => {
    expect(near(norm(FIRST), norm(FIRST.replace("developed", "built")))).toBe(true);
    expect(near(norm("Thank you."), norm("Thank you all."))).toBe(false);
  });
  it("is applied to the stored letter as it is read, with its checks kept for the sentences kept", () => {
    const t = normTailoring({ bullets: [], status: "done", cover: { text: `Version 1\n\n${FIRST} ${FIRST}`, dials: { warmth: 0.5, technical: 0.5, length: 0.5 },
      checks: [{ text: FIRST, supported: true, unsupported: [] }, { text: FIRST, supported: true, unsupported: [] }] } } as unknown as Tailoring);
    expect(t.cover!.text).toBe(FIRST);
    expect(t.cover!.checks).toHaveLength(1);
  });
});
