// Cover v3 C2+C3 acceptance in sample mode (no model): two jobs show different axes, and a steer moves the measured
// bar in the requested direction in at least 80% of the steers the bar offers (a refusal counts against).
import { describe, expect, it } from "vitest";
import { createSampleStore } from "../lib/jobstore";
import { canLeanAway, type CoverAxes } from "../lib/cover";

async function letterFor(store: ReturnType<typeof createSampleStore>, title: string, company: string) {
  const b = (await store.getProfile()).bullets.map((x) => x.text.replace(/\.$/, ""));
  return `I am applying for the ${title} role at ${company}.\n\nIn my last role I ${b[0]}. I also ${b[1]}.\n\n` +
    `Before that I ${b[2]}. I ${b[3]}.\n\nI would like to bring that to ${company}.`;
}

async function lean(store: ReturnType<typeof createSampleStore>, id: string, text: string, para: number, axis: number, pull: number) {
  const ps = text.split(/\n\s*\n/);
  for await (const e of store.coverEdit(id, { warmth: 0.5, technical: 0.5, length: 0.5 },
    { mode: "lean", from: ps.slice(0, para).join("\n\n") + "\n\n", para: ps[para], after: "\n\n" + ps.slice(para + 1).join("\n\n"), axis, pull },
    new AbortController().signal)) {
    if (e.type === "done") return e.text ? ps.map((p, i) => (i === para ? e.text! : p)).join("\n\n") : null;
  }
  return null;
}

describe("Cover v3 C2+C3 sample acceptance", () => {
  it("two jobs show different axes, and steers move the measured bar the asked way in at least 80% of cases", async () => {
    const store = createSampleStore();
    const inbox = await store.inbox();
    const jobs = [...inbox.top, ...inbox.below.items].filter((j) => j.event?.requirements?.length).slice(0, 4);
    expect(jobs.length).toBeGreaterThanOrEqual(2);
    const sets: string[] = [];
    let right = 0, cases = 0;
    for (const j of jobs) {
      const text = await letterFor(store, j.event.title, j.event.company?.name ?? "the company");
      const before: CoverAxes = await store.coverAxes(j.event_id, text);
      sets.push(before.axes.map((a) => a.label).sort().join("|"));
      for (const a of before.axes) {
        // Only the steers the bar offers: "away" where the paragraph has some of the theme (canLeanAway).
        for (const pull of canLeanAway(a, before.dead_band) ? [0.5, 1, -0.5, -1] : [0.5, 1]) {
          cases++;
          const next = await lean(store, j.event_id, text, a.para, a.id, pull);
          if (!next) continue;
          const after = (await store.coverAxes(j.event_id, next)).axes.find((x) => x.id === a.id)!;
          if (Math.sign(after.para_value - a.para_value) === Math.sign(pull)) right++;
        }
      }
    }
    expect(new Set(sets).size).toBeGreaterThan(1);
    expect(cases).toBeGreaterThan(8);
    expect(right / cases).toBeGreaterThanOrEqual(0.8);
  }, 60000);
});
