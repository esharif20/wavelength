// Cover feel 2 B: the prefetch made at rest shows its boxes on its own, lighter and not steering, with no extra call;
// a double click (expand) takes them as the owner's; a collapse clears them until the text changes.
import { describe, expect, it, vi } from "vitest"
import { createAttentionKnobs } from "../lib/spaceship/attentionknobs"
import type { AttentionBox } from "../lib/spaceship/attention"

const TEXT = "Ferrous Labs builds feature stores for model serving at scale"

function setup() {
  const calls = vi.fn()
  const source = async function* (_text: string): AsyncIterable<AttentionBox> {
    calls()
    yield { keyword: 2, before: 0, after: 1 }
    yield { keyword: 6, before: 1, after: 0 }
  }
  const textElement = document.createElement("div")
  textElement.textContent = TEXT
  document.body.append(textElement)
  const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg")
  const path = () => svg.appendChild(document.createElementNS("http://www.w3.org/2000/svg", "path"))
  const onChange = vi.fn()
  const knobs = createAttentionKnobs({
    source, textElement, mainCircle: () => ({ center: { x: 0, y: 0 }, radius: 7 }), toLayer: (p) => p,
    linkPath: path(), activeLinkPath: path(), autoLinkPath: path(), isPastEnd: () => false, onChange, onHover: () => {},
  })
  knobs.update(TEXT)
  return { knobs, calls, onChange }
}
const flush = () => new Promise((r) => setTimeout(r, 0))

describe("automatic attention boxes", () => {
  it("shows the prefetch's boxes without steering and without another call", async () => {
    const { knobs, calls, onChange } = setup()
    knobs.prefetch()
    await flush()
    expect(knobs.autoCount()).toBe(2)
    expect(knobs.leads()).toEqual([])
    expect(knobs.isExpanded()).toBe(false)
    expect(onChange).not.toHaveBeenCalled()
    expect(calls).toHaveBeenCalledTimes(1)
  })
  it("a double click's expand takes them as the owner's boxes from the same prefetch", async () => {
    const { knobs, calls } = setup()
    knobs.prefetch()
    await flush()
    await knobs.expand()
    expect(knobs.leads().map((l) => l.keyword)).toEqual(["builds", "model"])
    expect(knobs.autoCount()).toBe(0)
    expect(calls).toHaveBeenCalledTimes(1)
  })
  it("a collapse clears them until the text changes", async () => {
    const { knobs } = setup()
    knobs.prefetch()
    await flush()
    knobs.collapse()
    expect(knobs.autoCount()).toBe(0)
    knobs.prefetch()
    await flush()
    expect(knobs.autoCount()).toBe(0)
    knobs.update(`${TEXT} and more`)
    knobs.prefetch()
    await flush()
    expect(knobs.autoCount()).toBe(2)
  })
  it("gives the rail the automatic boxes as leads and spans, apart from the owner's (cover feel 3 G3)", async () => {
    const { knobs } = setup()
    knobs.prefetch()
    await flush()
    expect(knobs.autoLeads().map((l) => [l.before, l.keyword, l.after])).toEqual([["", "builds", " feature"], ["for ", "model", ""]])
    expect(knobs.autoSpans().map((s) => [s.keyword.start, s.isActive])).toEqual([[13, false], [39, false]])
    await knobs.expand()
    expect(knobs.autoLeads()).toEqual([])
    expect(knobs.autoSpans()).toEqual([])
  })
})
