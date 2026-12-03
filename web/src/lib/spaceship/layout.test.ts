import { describe, expect, it } from "vitest"
import { layoutLines, layoutNextLine, prepare } from "./layout"
import { countWords, firstWords } from "./words"

// One unit per character: a monospace column 10 characters wide.
const p = (t: string) => prepare(t, (s) => s.length)
const all = (t: string, w: number) => { const out: string[] = []; let c: number | undefined; for (let l; (l = layoutNextLine(p(t), w, c)); c = l.end) out.push(l.text); return out }

describe("spaceship layout (pretext stand-in)", () => {
  it("wraps whole words greedily and keeps paragraph breaks as blank lines", () => {
    expect(all("aaa bbb ccc dddd", 10)).toEqual(["aaa bbb", "ccc dddd"])
    expect(all("Dear team,\n\nI build things.", 10)).toEqual(["Dear team,", "", "I build", "things."])
    expect(all("supercalifragilistic ok", 10)).toEqual(["supercalifragilistic", "ok"])
  })
  it("shows only the words left of the caret on its line, and nothing past a word that cannot fit", () => {
    const t = p("aaa bbb ccc dddd")
    expect(layoutLines(t, { line: 0, x: 5 }, 10)).toEqual(["aaa"])
    expect(layoutLines(t, { line: 1, x: 3 }, 10)).toEqual(["aaa bbb", "ccc"])
    expect(layoutLines(t, { line: 1, x: 2 }, 10)).toEqual(["aaa bbb"])
    expect(layoutLines(p("supercalifragilistic ok"), { line: 3, x: 9 }, 10)).toEqual([])
  })
  it("counts and cuts by words as Spaceship does", () => {
    expect(countWords("Dear team,\n\nI build")).toBe(4)
    expect(firstWords("Dear team,\n\nI build things.", 3)).toBe("Dear team,\n\nI")
  })
})
