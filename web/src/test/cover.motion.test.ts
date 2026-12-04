// Vitest blanks CSS imports (`?raw` and `?inline` included), so the stylesheet is read from disk.
// @ts-expect-error The app's tsconfig leaves out Node's types on purpose; vitest runs this file in Node.
import { readFileSync } from "node:fs"
import { describe, expect, it } from "vitest"

// The Cover writer's looping animations run beside every drag on the page (the axis PullBars, the margin handles).
// One that animates a painted property (box-shadow, colours, sizes) repaints the page every frame on the main thread:
// the hint's box-shadow took the Cover PullBar drag to p95 33.3 ms at 6x CPU. Transform and opacity run on the
// compositor instead.
const cwd = (globalThis as unknown as { process: { cwd(): string } }).process.cwd()
// Vitest runs from web/ (ready.sh, CI) or from the repo root.
const css: string = [`${cwd}/src/index.css`, `${cwd}/web/src/index.css`].map((p) => { try { return readFileSync(p, "utf8") } catch { return "" } }).find(Boolean) ?? ""
const COMPOSITED = new Set(["transform", "translate", "scale", "rotate", "opacity"])

/** Every `@keyframes` block's body by name, braces balanced. */
function keyframes(src: string): Map<string, string> {
  const out = new Map<string, string>()
  const re = /@keyframes\s+([\w-]+)\s*\{/g
  for (let m = re.exec(src); m; m = re.exec(src)) {
    let depth = 1, i = re.lastIndex
    while (depth && i < src.length) depth += src[i] === "{" ? 1 : src[i] === "}" ? -1 : 0, i++
    out.set(m[1], src.slice(re.lastIndex, i - 1))
  }
  return out
}

/** The animation names that loop forever in rules whose selector is inside the Cover writer (`.sp`). */
function coverLoops(src: string): string[] {
  const names: string[] = []
  const noComments = src.replace(/\/\*[\s\S]*?\*\//g, "")
  for (const m of noComments.matchAll(/([^{}@]+)\{([^{}]*)\}/g)) {
    const [, selector, body] = m
    if (!/(^|[\s,]|:has\()\.sp([\s.:[>]|$)/.test(selector.trim())) continue
    for (const a of body.matchAll(/animation\s*:\s*([^;]+)/g)) {
      if (!/\binfinite\b/.test(a[1])) continue
      const name = a[1].split(/\s+/).find((w) => keyframes(src).has(w))
      if (name) names.push(name)
    }
  }
  return [...new Set(names)]
}

describe("Cover writer motion", () => {
  it("loops only compositor properties, so a drag beside it keeps 60 FPS", () => {
    const loops = coverLoops(css)
    // The playhead hint and the writing spinner, at least: an empty list means the parsing broke, not a pass.
    expect(loops).toEqual(expect.arrayContaining(["sp-ghost", "sp-spin"]))
    const kf = keyframes(css)
    for (const name of loops) {
      const props = [...kf.get(name)!.matchAll(/([\w-]+)\s*:/g)].map((p) => p[1])
      expect(props.filter((p) => !COMPOSITED.has(p)), `@keyframes ${name}`).toEqual([])
    }
  })
})
