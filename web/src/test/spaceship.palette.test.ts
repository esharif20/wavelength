// Cover feel 3 G5 (owner: "not as premium and polished as Spaceship"): one accent, orange (--hot), for what is
// changing now, and ink greys for the rest. No blue, purple, green or red on the letter.
// @ts-expect-error The app's tsconfig leaves out Node's types on purpose; vitest runs this file in Node.
import { readFileSync } from "node:fs"
import { describe, expect, it } from "vitest"

// Vitest blanks CSS imports (`?raw` included), so the stylesheets are read from disk, from web/ or the repo root.
const cwd = (globalThis as unknown as { process: { cwd(): string } }).process.cwd()
const read = (rel: string): string => [`${cwd}/${rel}`, `${cwd}/web/${rel}`].map((p) => { try { return readFileSync(p, "utf8") as string } catch { return "" } }).find(Boolean) ?? ""
const spaceship = read("src/lib/spaceship/spaceship.css")
const index = read("src/index.css")

/** The rules of index.css that draw on the letter: its highlights, boxes, demo, HUD, knobs and crosshair (chrome focus rings keep --active). */
const coverRules = index.split("}").filter((r: string) => /::highlight\(|\.sp-boxes|\.sp-demo|\.sp-hud|\.knob|\.sp-cursor|\.sp-picked|\.sp-text/.test(r)).join("}")

describe("the cover's palette", () => {
  it("reads the stylesheets", () => expect(spaceship.length * index.length).toBeGreaterThan(0))

  it("has no hue but the accent on the letter, its highlights, knobs and crosshair", () => {
    for (const css of [spaceship, coverRules]) {
      expect(css).not.toMatch(/#3b82f6|#a855f7|#2ea043|#6b7cff|var\(--active\)|var\(--accent/i)
      expect(css).not.toMatch(/::highlight\([^)]*\)\s*\{[^}]*fault/)
    }
  })

  it("draws the changed-word ghost in the accent and realised vectors in ink steps", () => {
    expect(spaceship).toMatch(/::highlight\(steer-ghost-4\)[^}]*var\(--hot\)/)
    expect(spaceship).toMatch(/--tint-1: var\(--ink-2\)/)
    expect(index).toMatch(/\.sp-cursor\[data-live\] \{ --line: var\(--ink-4\); \}/)
  })
})
