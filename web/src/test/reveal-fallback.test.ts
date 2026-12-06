// Lane clen: a double-click reveal whose own look-ahead call is refused (429, the share spent) shows the last phrases
// that came back and are still in the text (live wl-e2e: 0 boxes though an earlier look-ahead had sent 2 phrases).
import { describe, expect, it, vi } from "vitest"
import { createLookahead } from "../lib/spaceship/lookahead"
import { createWriter } from "../lib/spaceship/writer"
import type { TextSource } from "../lib/spaceship/textstream"
import { simParity, type ParitySources } from "../lib/spaceship/parity"

const LETTER = "I build feature stores in Go at Kestrel. I ran Kubernetes clusters in production for two years. I would like to talk."
const refused = () => Object.assign(new Error("the fast model's share for today is spent"), { status: 429, code: "fast_unavailable" })

function mount(lookahead: ParitySources["lookahead"]) {
  document.body.innerHTML = `<div class="sp-root"><div class="sp-page"><div class="sp-text"></div></div>
    <div class="sp-layer"><svg><path class="fl"/><path class="tl"/><g class="hud"/></svg><button class="sp-main"></button><template><button class="future knob"></button></template></div>
    <div class="sp-cursor"></div><div class="sp-status"></div></div>`
  const q = <T extends Element>(s: string) => document.querySelector<T>(s)!
  const source: TextSource = { async *complete() { throw Object.assign(refused(), { final: true }) } }
  const handle = q<HTMLButtonElement>(".sp-main")
  const w = createWriter({ root: q(".sp-root"), text: q(".sp-text"), handle, futureLinks: q(".fl"), tunedLink: q(".tl"), hud: q(".hud"), knobLayer: q(".sp-layer"), template: q("template"), cursor: q(".sp-cursor"), status: q(".sp-status") },
    { source, dimensions: [], parity: { ...simParity, lookahead }, initial: LETTER })
  const boxes = () => Number(q('.sp-status [data-field="boxes"] b')?.textContent ?? 0)
  return { w, handle, boxes }
}

describe("a refused reveal falls back to the last phrases still in the text", () => {
  it("shows the earlier look-ahead's 2 boxes, and the status counts them, at the end of a finished letter", async () => {
    let n = 0
    const lookahead = vi.fn<ParitySources["lookahead"]>(async () => {
      if (n++ === 0) return { phrases: ["build [feature] stores", "ran [Kubernetes] clusters"], dims: [] }
      throw refused()
    })
    const { w, handle, boxes } = mount(lookahead)
    handle.dispatchEvent(new KeyboardEvent("keydown", { key: "End", bubbles: true }))
    // The rest prefetch for the first two sentences: answered.
    for (let i = 0; i < 5; i++) handle.dispatchEvent(new KeyboardEvent("keydown", { key: "ArrowLeft", bubbles: true }))
    await vi.waitFor(() => expect(lookahead).toHaveBeenCalledTimes(1), { timeout: 3000 })
    // Back to the end: a new key, and its call (the reveal's) is refused.
    handle.dispatchEvent(new KeyboardEvent("keydown", { key: "End", bubbles: true }))
    handle.dispatchEvent(new MouseEvent("dblclick", { bubbles: true }))
    await vi.waitFor(() => expect(boxes()).toBe(2), { timeout: 3000 })
    w.dispose()
  })

  it("keeps older phrases too: the most recent ones still in the text are shown", async () => {
    const answers = [
      { phrases: ["build [feature] stores", "ran [Kubernetes] clusters"], dims: [] },
      { phrases: ["a [scheduler] in Rust"], dims: [] }, // a pass that was then dragged back over
    ]
    let n = 0
    const la = createLookahead(async () => { const a = answers[n++]; if (a) return a; throw refused() }, () => [])
    const reveal = async (text: string) => { const got = []; for await (const b of la.attention(text, new AbortController().signal)) got.push(b); return got }
    await reveal("I build feature stores in Go. I ran Kubernetes clusters for years.")
    await reveal("I build feature stores in Go. I ran Kubernetes clusters for years. I wrote a scheduler in Rust.")
    // Dragged back over the Rust sentence: its phrase is gone, the two before it are still in the text.
    expect(await reveal("I build feature stores in Go. I ran Kubernetes clusters for years. I like it.")).toHaveLength(2)
  })

  it("waits for a look-ahead still in flight when the reveal's own call is refused at once", async () => {
    let n = 0
    let answer!: () => void
    const la = createLookahead(async () => {
      if (n++ === 0) { await new Promise<void>((r) => (answer = r)); return { phrases: ["build [feature] stores", "ran [Kubernetes] clusters"], dims: [] } }
      throw refused()
    }, () => [])
    const boxes = async (text: string) => { const got = []; for await (const b of la.attention(text, new AbortController().signal)) got.push(b); return got }
    const early = boxes("I build feature stores in Go. I ran Kubernetes clusters for years.") // the rest prefetch, slow
    const shown = boxes("I build feature stores in Go. I ran Kubernetes clusters for years. I like it.") // the reveal, refused
    await Promise.resolve()
    answer()
    expect(await shown).toHaveLength(2)
    await early
  })
})
