import { describe, expect, it } from "vitest"
import { changedSpans, wordDiff } from "./worddiff"

describe("wordDiff", () => {
  it("keeps shared words and marks the rest", () => {
    expect(wordDiff("handled 2k requests per second.", "served 2k card payments per second.")).toEqual([
      { kind: "del", text: "handled" }, { kind: "ins", text: "served" }, { kind: "same", text: "2k" },
      { kind: "del", text: "requests" }, { kind: "ins", text: "card payments" }, { kind: "same", text: "per second." },
    ])
  })
  it("handles empty sides", () => {
    expect(wordDiff("", "new words")).toEqual([{ kind: "ins", text: "new words" }])
    expect(wordDiff("old", "")).toEqual([{ kind: "del", text: "old" }])
  })
})

describe("changedSpans", () => {
  it("spans each run of new words in the new text, offset by at", () => {
    const from = "I built a small tool for the team."
    const to = "I built a fast internal tool for the team."
    const spans = changedSpans(from, to, 10)
    expect(spans.map(({ start, end }) => to.slice(start - 10, end - 10))).toEqual(["fast internal"])
  })
  it("gives nothing for the same text or a pure deletion", () => {
    expect(changedSpans("a b c", "a b c")).toEqual([])
    expect(changedSpans("a b c", "a c")).toEqual([])
  })
})
