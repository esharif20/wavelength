import { describe, expect, it } from "vitest"
import { createSplice, repeatedWords } from "./splice"

/** Runs `chunks` through one pass's guard and returns what reached the letter. */
const pass = (prefix: string, chunks: string[]) => {
  const s = createSplice(prefix)
  return chunks.map((c) => s.push(c)).join("") + s.end()
}

describe("cover v4 A1: a pass never repeats the letter it continues", () => {
  const OPEN = "I am writing about the Junior Platform Engineer role at Fernhill Labs."
  const PARTIAL = "I am writing about the Junior Platform"

  it("the owner's case: a restart of a half sentence is not appended to it", () => {
    const out = pass(PARTIAL, ["I am ", "writing about the ", "Junior Platform Engineer", " role at Fernhill Labs."])
    expect(PARTIAL + out).toBe(OPEN)
  })

  it("a restart of the whole letter drops everything already there", () => {
    const prefix = "Alpha ships parsers. Beta reads"
    const out = pass(prefix, ["Alpha ships parsers. Beta reads logs", " in Go."])
    expect(prefix + out).toBe("Alpha ships parsers. Beta reads logs in Go.")
  })

  it("a restart of the anchor's sentence after full ones drops only that sentence's words", () => {
    const prefix = "I ship Go services. At Kestrel I led the"
    const out = pass(prefix, ["At Kestrel I led", " the move to queues."])
    expect(prefix + out).toBe("I ship Go services. At Kestrel I led the move to queues.")
  })

  it("an honest continuation passes through at once, even when it shares a first word", () => {
    const s = createSplice("I ship Go services. At Kestrel I led the")
    expect(s.push(" migration of billing.")).toBe(" migration of billing.")
    expect(createSplice("I ship Go services. I").push(" also ")).toBe(" also ")
    // Words that start one of its sentences are held only until they part from it.
    const t = createSplice("I ship Go services. At Kestrel I led the")
    expect(t.push("At Kestrel ")).toBe("")
    expect(t.push("we cut costs.")).toBe("At Kestrel we cut costs.")
    expect(t.end()).toBe("")
  })

  it("a chunk cut inside a word waits for the word", () => {
    expect(repeatedWords("I am writing about", "I am wri", false)).toBeNull()
    expect(repeatedWords("I am writing about", "Thanks for", false)).toBe(0)
  })

  it("nothing to continue: no holding back", () => {
    expect(pass("", ["Hello ", "there."])).toBe("Hello there.")
  })
})
