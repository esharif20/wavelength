import { describe, expect, it } from "vitest"
import { wordDiff } from "./worddiff"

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
