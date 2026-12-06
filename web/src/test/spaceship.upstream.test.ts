// Cover feel 3 owner override (2026-12-06): the controls are upstream Spaceship's exactly, with the same gestures,
// thresholds and timings. Each value below is copied from upstream src/text/<file> (chuanqisun/spaceship, MIT); the
// test reads our port's source and fails if any of them drifts.
import { describe, expect, it } from "vitest"
import hold from "../lib/spaceship/hold.ts?raw"
import writer from "../lib/spaceship/writer.ts?raw"
import futureknobs from "../lib/spaceship/futureknobs.ts?raw"
import futurehud from "../lib/spaceship/futurehud.ts?raw"
import attentionknobs from "../lib/spaceship/attentionknobs.ts?raw"
import connections from "../lib/spaceship/connections.ts?raw"
import fanaxis from "../lib/spaceship/fanaxis.ts?raw"
import leftrail from "../lib/spaceship/leftrail.ts?raw"
import marginpins from "../lib/spaceship/marginpins.ts?raw"
import realization from "../lib/spaceship/realization.ts?raw"

/** Upstream file -> our file's source, and the constants upstream declares there, as written. */
const UPSTREAM: { file: string; ours: string; constants: Record<string, string> }[] = [
  { file: "hold.ts", ours: hold, constants: { STILL_TOLERANCE_PX: "4", SWEEP_DELAY_MS: "100", DOUBLE_PRESS_PX: "8" } },
  {
    file: "main.ts",
    ours: writer,
    constants: { DWELL_MS: "100", BUFFER_WORDS: "300", RETRY_MS: "1000", MAX_RETRY_MS: "16000", HOLD_MS: "400", DOUBLE_PRESS_MS: "400", RAIL_GAP_PX: "12", DRAG_SPEED_FULL: "1.2" },
  },
  {
    file: "future-knobs.ts",
    ours: futureknobs,
    constants: { MENU_DEAD_ZONE_PX: "24", MENU_GATE_PX: "96", MENU_LOADING_GRACE_MS: "60", DRAG_SPEED_FULL: "1.2", MAX_TICKS_PER_MOVE: "4", DOUBLE_CLICK_MS: "500" },
  },
  {
    file: "future-hud.ts",
    ours: futurehud,
    constants: {
      SWING_RADIANS: "Math.PI / 3", STRENGTH_RANGE_PX: "200", MARK_LENGTH_PX: "12", MINOR_MARK_PX: "4", LABEL_GAP_PX: "12", LABEL_LINE_HEIGHT_PX: "14",
      LABEL_PADDING_PX: "3", DOT_RADIUS_PX: "3", CENTERED_RADIANS: "Math.PI / 18", GRADUATIONS: "40", NUMBERED_EVERY: "10", NUMERAL_INSET_PX: "18",
      STRENGTH_RINGS: "[0.25, 0.5, 0.75]", RULER_STEPS: "10", RULER_MAJOR_EVERY: "5", RULER_MARK_PX: "2", BACKDROP_REACH_PX: "110",
      BACKDROP_REACH_RADIANS: "Math.PI / 7",
    },
  },
  { file: "attention-knobs.ts", ours: attentionknobs, constants: { SHADE_LEVELS: "5" } },
  { file: "connections.ts", ours: connections, constants: { BOX_DELAY_MS: "150", TIP_DELAY_MS: "400", MAX_SENTENCES: "20", MAX_CACHED: "50" } },
  {
    file: "fan-axis.ts",
    ours: fanaxis,
    constants: { AXIS_STEP_RADIANS: "Math.PI / 12", SAMPLE_STEP_RADIANS: "Math.PI / 18", SAMPLE_REACH_PX: "48", MARGIN_X_PX: "96", MARGIN_Y_PX: "16" },
  },
  { file: "left-rail.ts", ours: leftrail, constants: { SEGMENTS: "10", NUMBERED_EVERY: "5", SETTLE_MS: "300", TRACE_MS: "60" } },
  { file: "margin-pins.ts", ours: marginpins, constants: { GAP_PX: "8" } },
  { file: "realization-tracker.ts", ours: realization, constants: { REQUEST_DELAY_MS: "300", MAX_SENTENCES: "20", MAX_CACHED: "1000" } },
]

/**
 * Upstream values we keep different on purpose, each for a measured reason. Upstream future-knobs.ts has
 * REALIZED_CONFIDENCE = 0.8; live cover scores never reached it (spaceship.pinthreshold.test), so ours is 0.7.
 */
const MEASURED_EXCEPTIONS = { "future-knobs.ts REALIZED_CONFIDENCE": { upstream: "0.8", ours: "0.7" } }

const valueOf = (src: string, name: string) => src.match(new RegExp(`^(?:export )?const ${name} = (.+?)\\s*$`, "m"))?.[1]

describe("the controls' constants are upstream Spaceship's", () => {
  for (const { file, ours, constants } of UPSTREAM) {
    for (const [name, upstream] of Object.entries(constants)) {
      it(`${file} ${name} = ${upstream}`, () => expect(valueOf(ours, name)).toBe(upstream))
    }
  }

  it("the vector gesture is upstream's: a double press, the second held (secondPressWithin, never a single hold)", () => {
    expect(writer).toMatch(/secondPressWithin: DOUBLE_PRESS_MS/)
    expect(writer).not.toMatch(/notSecondPressWithin/)
  })

  it("the one measured exception is still the only one", () => {
    expect(valueOf(realization, "REALIZED_CONFIDENCE")).toBe(MEASURED_EXCEPTIONS["future-knobs.ts REALIZED_CONFIDENCE"].ours)
  })
})
