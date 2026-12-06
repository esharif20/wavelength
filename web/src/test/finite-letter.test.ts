// Lane clen: a cover letter is finite. Live wl-e2e: the saved letter grew to 794 words with no closing, as top-ups and
// write-ons kept continuing a letter that had ended. Fictional text only.
import { describe, expect, it, vi } from "vitest"
import { letterLength } from "../lib/cover"
import { lengthState, showStatus } from "../lib/spaceship/statusline"
import { createWriter } from "../lib/spaceship/writer"
import type { TextSource } from "../lib/spaceship/textstream"

const LETTER = Array.from({ length: 8 }, (_, i) => `I tuned the orchid queue in batch ${["one", "two", "three", "four", "five", "six", "seven", "eight"][i]}.`).join(" ")

function mount(source: TextSource, length?: () => { target: number; cap: number }) {
  document.body.innerHTML = `<div class="sp-root"><div class="sp-page"><div class="sp-text"></div></div>
    <div class="sp-layer"><svg><path class="fl"/><path class="tl"/><g class="hud"/></svg><button class="sp-main"></button><template><button class="future knob"></button></template></div>
    <div class="sp-cursor"></div><div class="sp-status"></div></div>`
  const q = <T extends Element>(s: string) => document.querySelector<T>(s)!
  return createWriter({ root: q(".sp-root"), text: q(".sp-text"), handle: q(".sp-main"), futureLinks: q(".fl"), tunedLink: q(".tl"), hud: q(".hud"), knobLayer: q(".sp-layer"), template: q("template"), cursor: q(".sp-cursor"), status: q(".sp-status") },
    { source, dimensions: [], ...(length ? { length } : {}) })
}

describe("the letter's length", () => {
  it("is the tailor's target and cap at each length dial value", () => {
    expect(letterLength(0.5)).toEqual({ target: 500, cap: 575 })
    expect(letterLength(0)).toEqual({ target: 380, cap: 436 })
    expect(letterLength(1)).toEqual({ target: 620, cap: 713 })
  })

  it("turns the word count amber near the target, and says how far it is", () => {
    expect(lengthState({ total: 400, target: 500, cap: 575 })).toBeUndefined()
    expect(lengthState({ total: 450, target: 500, cap: 575 })).toBe("near")
    expect(lengthState({ total: 500, target: 500, cap: 575 })).toBe("full")
    expect(lengthState({ total: 575, target: 500, cap: 575 })).toBe("cap")
    const el = document.createElement("div")
    showStatus(el, { isGenerating: false, words: 460, buffer: 0, steering: 0, length: { total: 460, target: 500, cap: 575 } })
    const words = el.querySelector<HTMLElement>('[data-field="words"]')!
    expect(words.dataset.length).toBe("near")
    expect(words.title).toBe("460 of about 500 words")
    showStatus(el, { isGenerating: false, words: 300, buffer: 0, steering: 0, length: { total: 300, target: 500, cap: 575 } })
    expect(el.querySelector<HTMLElement>('[data-field="words"]')!.dataset.length).toBeUndefined()
  })
})

describe("the writer stops at the letter's target", () => {
  it("does not top up a letter at its target after a failed pass, or on Write on from its end", async () => {
    let calls = 0
    const source: TextSource = {
      async *complete() {
        calls++
        yield LETTER
        throw new Error("the model stopped part-way")
      },
    }
    const w = mount(source, () => ({ target: 30, cap: 34 }))
    w.start()
    await vi.waitFor(() => expect(w.text()).toContain("batch eight"))
    // The failed pass is retried after 1 s while the letter is short of its target; at it, never.
    await new Promise((r) => setTimeout(r, 1300))
    expect(calls).toBe(1)
    w.resume()
    await new Promise((r) => setTimeout(r, 50))
    expect(calls).toBe(1)
    w.dispose()
  })

  it("still tops up a letter short of its target", async () => {
    let calls = 0
    const source: TextSource = {
      async *complete() {
        calls++
        if (calls === 1) { yield "I tuned the orchid queue."; throw new Error("the model stopped part-way") }
        yield " I would like to talk."
      },
    }
    const w = mount(source, () => ({ target: 500, cap: 575 }))
    w.start()
    await vi.waitFor(() => expect(calls).toBe(2), { timeout: 3000 })
    w.dispose()
  })
})
