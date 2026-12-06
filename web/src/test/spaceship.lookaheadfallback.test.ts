// Cover feel 3 B (owner's live recording 2026-12-06: every look-ahead 429): the fan always has options (the job's axes
// and the catalogue), the automatic boxes come from links when the look-ahead is refused, and a refusal stops the
// prefetches for the letter (a reveal may try once).
import { describe, expect, it, vi } from "vitest"
import { CATALOGUE_DIMS, candidatePhrases, createLookahead, jobDimsOf, menuOf, type LookaheadFetch } from "../lib/spaceship/lookahead"

const TEXT = "I am applying for the Platform role. I ran Go services for a courier firm. I cut missed pickups by a fifth with queue scheduling."
const refuse: LookaheadFetch = vi.fn(async () => { throw Object.assign(new Error("429"), { status: 429 }) })
const collect = async <T>(it: AsyncIterable<T>) => { const out: T[] = []; for await (const x of it) out.push(x); return out }
const AXES = [
  { label: "Kubernetes in production", source: "requirement", evidence: [{}] },
  { label: "On-call ownership", source: "requirement", evidence: [{}] },
  { label: "Terraform", source: "requirement", evidence: [] },
]

describe("the fan's menu without a look-ahead", () => {
  it("job axes first, then the catalogue, 5 in all, never a taken axis", () => {
    const job = jobDimsOf(AXES)
    expect(job).toEqual([{ name: "emphasis", options: ["Kubernetes in production", "On-call ownership"], source: "job" }])
    const menu = menuOf([], job, ["Tone"])
    expect(menu.map((d) => d.name)).toEqual(["emphasis", "warmth", "confidence", "specificity", "pace"])
    expect(menu[0]).toMatchObject({ kind: "choice", source: "job" })
  })

  it("a look-ahead's dims reorder and enrich the menu, not replace it", () => {
    const menu = menuOf([{ name: "focus", options: ["Courier firm", "Thesis"], source: "catalogue" }], [], [])
    expect(menu.map((d) => d.name)).toEqual(["focus", ...CATALOGUE_DIMS.slice(0, 4).map((d) => d.name)])
  })

  it("a refused look-ahead still gives a full menu", async () => {
    const la = createLookahead(refuse, () => [], { jobDims: () => jobDimsOf(AXES) })
    const dims = await collect(la.dimensions({ text: TEXT, leads: [], taken: [] }, new AbortController().signal))
    expect(dims.map((d) => d.name)).toEqual(["emphasis", "tone", "warmth", "confidence", "specificity"])
  })
})

describe("automatic boxes without a look-ahead", () => {
  it("candidates come from the last 2 complete sentences", () => {
    const c = candidatePhrases(TEXT + " And then")
    expect(c).toContain("ran Go services")
    expect(c).toContain("cut missed pickups")
    expect(c.some((p) => /Platform/.test(p))).toBe(false)
  })

  it("the phrases with the highest links score become the boxes", async () => {
    const links = vi.fn(async (phrases: string[], _focus: string, _signal: AbortSignal) => phrases.map((p) => (p === "queue scheduling" ? 0.9 : p === "courier firm" ? 0.6 : 0)))
    const la = createLookahead(refuse, () => [], { links })
    const boxes = await collect(la.attention(TEXT, new AbortController().signal))
    expect(links).toHaveBeenCalledTimes(1)
    expect(links.mock.calls[0][1]).toBe("I cut missed pickups by a fifth with queue scheduling.")
    const words = TEXT.toLowerCase().replace(/[.,]/g, "").split(/\s+/)
    expect(boxes.map((b) => words[b.keyword])).toEqual(["scheduling", "firm"])
  })
})

describe("backing off after a refusal", () => {
  it("one refused call, then silence while scrubbing; a reveal tries once", async () => {
    const fetch = vi.fn<LookaheadFetch>(async () => { throw Object.assign(new Error("429"), { status: 429 }) })
    const la = createLookahead(fetch, () => [])
    const words = TEXT.split(" ")
    await la.get(TEXT, []).catch(() => {})
    expect(fetch).toHaveBeenCalledTimes(1)
    for (let n = 3; n < words.length; n++) await la.get(words.slice(0, n).join(" "), []).catch(() => {})
    expect(fetch).toHaveBeenCalledTimes(1)
    expect(la.isRefused()).toBe(true)
    await la.get(TEXT + " More.", [], true).catch(() => {})
    expect(fetch).toHaveBeenCalledTimes(2)
    await la.get(TEXT + " Even more.", [], true).catch(() => {})
    expect(fetch).toHaveBeenCalledTimes(2)
  })

  it("never two calls for the same text, at once or after a failure", async () => {
    const fetch = vi.fn<LookaheadFetch>(async () => ({ phrases: [], dims: [] }))
    const la = createLookahead(fetch, () => [])
    await Promise.all([la.get(TEXT, []), la.get(TEXT + " Half a", []), la.get(TEXT, [])])
    expect(fetch).toHaveBeenCalledTimes(1)
    const refusing = vi.fn<LookaheadFetch>(async () => { throw Object.assign(new Error("429"), { status: 429 }) })
    const lb = createLookahead(refusing, () => [])
    await Promise.allSettled([lb.get(TEXT, []), lb.get(TEXT, [])])
    await lb.get(TEXT, []).catch(() => {})
    expect(refusing).toHaveBeenCalledTimes(1)
  })
})
