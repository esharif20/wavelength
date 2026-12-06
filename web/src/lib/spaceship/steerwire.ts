// Wavelength's: a Steering as the note request carries it (the tailor's contract for /cover/stream mode note). The
// server renders upstream live-completion.ts's KEY PHRASES and CONTROLS blocks from these, so the phrase keeps the
// keyword in [brackets] and the value is spoken as `valueOf` speaks it.
import type { Lead, LeadSource } from "./attention"
import { strengthLevelOf, valueOf, type Control, type StrengthLevel } from "./dimension"
import type { Steering } from "./textstream"

export type WireLead = { phrase: string; keyword: string; source: LeadSource }
export type WireControl = { dimension: string; value: string; strength: StrengthLevel }
export type WireSteering = { leads: WireLead[]; controls: WireControl[] }

/** Upstream's `${before}[${keyword}]${after}`, cut to the contract's 200 characters. */
export function leadPhrase({ before, keyword, after }: Lead) {
  return `${before}[${keyword}]${after}`.slice(0, 200)
}

/** At most 5 leads and 3 controls, each field cut to the contract's length. */
export function steerWire({ leads, controls }: Steering): WireSteering {
  return {
    // An ad phrase or a CV line (cover feel 2) is sent as selected; the server asks for it as "emphasise: <phrase>"
    // or "draw on: <line>".
    leads: leads.slice(0, 5).map((l) => l.source === "ad" || l.source === "cv"
      ? { phrase: l.keyword.slice(0, 200), keyword: l.keyword.slice(0, 40), source: l.source }
      : { phrase: leadPhrase(l), keyword: l.keyword.slice(0, 40), source: "letter" as const }),
    controls: controls.slice(0, 3).map((c: Control) => ({ dimension: c.dimension.name.slice(0, 32), value: valueOf(c).slice(0, 32), strength: strengthLevelOf(c.strength) })),
  }
}

/** Upstream's controlLine, as the server renders a wire control (no options list: a letter control carries its value). */
export function controlLine({ dimension, value, strength }: WireControl) {
  return `${dimension}: ${value} (${strength})`
}
