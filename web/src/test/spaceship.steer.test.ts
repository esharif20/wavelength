// Spaceship parity §7 #3 (web half): the note request carries upstream's key phrases and controls, as the tailor's
// contract takes them, and only after kept text.
import { describe, expect, it } from "vitest"
import { coverSource } from "../lib/coverstream"
import { controlLine, steerWire } from "../lib/spaceship/steerwire"
import type { Dimension } from "../lib/spaceship/dimension"

const tone: Dimension = { name: "tone", kind: "scale", low: "reserved", high: "warm" }
const focus: Dimension = { name: "focus", kind: "choice", options: ["Northwind Bank", "ledger migration"] }

describe("steering on the wire", () => {
  it("brackets the keyword, speaks the value and snaps the strength", () => {
    const w = steerWire({
      leads: [{ before: "moved our ", keyword: "ledger", after: " onto streams" }],
      controls: [{ dimension: tone, position: 0.95, strength: 0.9 }, { dimension: focus, position: 0.7, strength: 0.2 }, { dimension: tone, position: 0.5, strength: 0.5 }],
    })
    expect(w.leads).toEqual([{ phrase: "moved our [ledger] onto streams", keyword: "ledger", source: "letter" }])
    // Cover feel 2 D: an ad phrase is sent as selected, tagged ad (the server writes "emphasise: <phrase>").
    const ad = steerWire({ leads: [{ before: "", keyword: "on-call rota for payments", after: "", source: "ad" }], controls: [] })
    expect(ad.leads).toEqual([{ phrase: "on-call rota for payments", keyword: "on-call rota for payments", source: "ad" }])
    // A CV evidence line goes as selected too, tagged cv (the server writes "draw on: <line>").
    const cv = steerWire({ leads: [{ before: "", keyword: "Ran Kubernetes clusters", after: "", source: "cv" }], controls: [] })
    expect(cv.leads).toEqual([{ phrase: "Ran Kubernetes clusters", keyword: "Ran Kubernetes clusters", source: "cv" }])
    expect(w.controls.map(controlLine)).toEqual(["tone: very warm (strong)", "focus: ledger migration (slight)", "tone: midway between reserved and warm (moderate)"])
    expect(w.controls.every((c) => c.value.length <= 32)).toBe(true)
  })

  it("sends leads and controls only when there are some, and only after kept text", async () => {
    const bodies: Record<string, unknown>[] = []
    const open = async (_p: string, _s: AbortSignal, body?: unknown) => { bodies.push(body as Record<string, unknown>); return new Response("event: done\ndata: {}\n\n").body! }
    const dials = { warmth: 0.5, technical: 0.5, length: 0.5 }
    const steer = steerWire({ leads: [{ before: "", keyword: "ledger", after: " work" }], controls: [{ dimension: tone, position: 0, strength: 1 }] })
    const drain = async (it: AsyncIterable<unknown>) => { for await (const e of it) void e }
    await drain(coverSource(open as never, "ev1", dials, "I build ledgers. ", 1, new AbortController().signal, false, false, steer))
    await drain(coverSource(open as never, "ev1", dials, "I build ledgers. ", 1, new AbortController().signal, false, false, { leads: [], controls: [] }))
    await drain(coverSource(open as never, "ev1", dials, "", 0, new AbortController().signal, false, false, steer))
    expect(bodies[0]).toMatchObject({ leads: [{ phrase: "[ledger] work", keyword: "ledger" }], controls: [{ dimension: "tone", value: "very reserved", strength: "strong" }] })
    expect(bodies[1]).not.toHaveProperty("leads")
    expect(bodies[1]).not.toHaveProperty("controls")
    expect(bodies[2]).not.toHaveProperty("leads")
  })
})
