import { describe, expect, it } from "vitest"
import { patchChildren } from "./patch"

const svg = (html: string) => { const g = document.createElementNS("http://www.w3.org/2000/svg", "g"); g.innerHTML = html; return g }

describe("patchChildren", () => {
  it("keeps matching nodes, writes only what changed, and adds or drops the rest", () => {
    const host = svg('<path d="M0 0" data-x=""></path><text>3</text>')
    const [path, text] = [...host.childNodes]
    patchChildren(host, [...svg('<path d="M1 1"></path><text>4</text><circle r="2"></circle>').childNodes])
    expect(host.childNodes[0]).toBe(path)
    expect(host.childNodes[1]).toBe(text)
    expect(host.innerHTML).toBe('<path d="M1 1"></path><text>4</text><circle r="2"></circle>')
    patchChildren(host, [...svg('<text>5</text>').childNodes])
    expect(host.innerHTML).toBe("<text>5</text>")
  })
})
