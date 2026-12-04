# Lag trace: Steer spoke, Why spider, Stretch

Run 2026-12-03 by lane mail. Read-only on live first, then fixes in my files.

- **Live:** https://wavelength-es01.web.app, signed in as the test account `wl-e2e`. The password was read from Secret Manager into an env var and never printed. Chrome at 1512x982.
- **Harness:** `web/qa/lag-trace.mjs`.
  - It scripts each drag as 60 pointer moves one frame apart, with a Chrome trace (devtools.timeline) running.
  - It records a rAF frame log, long animation frames with script attribution, and the list order at press, at release and when the api's list lands.
  - It also records every api call with its timing.
  - `INBOX_N=300` pads the real `/inbox` reply with copies of its own jobs, because the test account has only 5. `CPU_THROTTLE=4` is a slow laptop.
  - `SAMPLE=1` runs it against a local production build of the mock page, used to check the fixes before they ship.
- **Budget:** 16.7 ms a frame (60 FPS). A frame counts as janky above 25 ms (1.5 frames). Each pointermove's handler must stay well under 4 ms.
- Each run saved weights to the test account. I restored them afterwards: the first spoke back to 0.5, Stretch to 0.85.

## Answers

**1. Is time lost per frame during the drag, or on release? On release.**

On live, during the drag, every setup holds the budget:

| Drag | Inbox | CPU | Frame p95 / max | Janky frames | Worst pointermove | Forced layouts |
|---|---|---|---|---|---|---|
| Steer spoke | real (5) | 1x | 16.8 / 16.8 ms | 0/123 | 0.3 ms | 6 (2.5 ms) |
| Why spider | real | 1x | 16.7 / 16.8 | 0/118 | 0.2 | 0 |
| Stretch | real | 1x | 16.8 / 16.8 | 0/117 | 0.5 | 0 |
| Steer | 300 | 4x | 16.8 / 16.8 | 0/140 | 1.8 | 1 (8.7 ms) |
| Why | 300 | 4x | 16.8 / 16.8 | 0/124 | 1.1 | 0 |
| Stretch | 300 | 4x | 16.7 / 16.8 | 0/120 | 1.9 | 0 |

There were no long animation frames (50 ms or more) during or after any drag.

What the owner feels is the release. Every release sends `PATCH /profile` (0.5 to 0.75 s), then `GET /inbox` (2.9 to 4.1 s) and `GET /activity/summary` (2.9 to 4.6 s).

- **Steer:** the list re-ranks in the browser during the drag (0 of 5 rows in place at release). 3.6 s later the api's list landed and moved it again: only 2 of 5 rows stayed where the drag left them.
- **Why spider:** the same jump, at 3.8 s, with 2 of 4 rows in place.
- **The cause:** the api builds today's list from top and below together, dated postings first and then by score, and cuts at the daily cap (services/api core.Inbox). Only then does it order the list by CV evidence (spokes.go). The browser re-ranked top and below separately, so a job that crossed the cut never moved until the reply came. The user sees the list settle, then about 4 s later rows swap, appear or vanish.

**2. Does any measured size depend on text that changes mid-drag? One case, plus two per-move reads.**

- **Stretch's value text.** "My CV only" becomes "85% toward <target role>" and sits above the track. With a long target role it wraps or unwraps mid-drag, which moves the track and the Why panel under the pointer.
- **The Dial track box and the Radar's screen matrix were read on every pointermove.** After the list's re-render, each read forced a layout (the 6 forced layouts on Steer).
- No ResizeObserver fired during a drag: the stage and the Why spider keep their size, and the foot text does not change.

**3. Does Stretch call the server per move? No.**

Its moves change only local state. One `PATCH /profile` goes out on release, then the same 4 s reload. But the list cannot preview Stretch: the browser has no dot products for the CV-to-target blend. So the drag shows nothing until about 4.5 s after release.

## Fix list

### Fixed in my files (lane mail, this commit)

1. **Re-rank top and below as one pool, the api's way** (`lib/live.ts` `rerankPool`, used by `InboxView`). Dated postings come first, then score, cut where the api cut (today's count), then CV evidence order. Jobs now cross the cut during the drag, as the api's reply will.
   - Tests: crossing the cut, dated before undated, evidence order after the cut.
2. **FLIP that holds up during a drag** (`lib/flip.ts`). Rank changes slide using transform only, and new rows fade in using opacity only.
   - Positions come from offsetTop, so a scrolled list no longer gives wrong offsets.
   - A row still sliding when the order changes again starts from where it is drawn, rather than snapping to its old slot.
   - Layout is read once per order change, with reads before writes.
   - It is skipped when Web Animations is missing; before this, jsdom crashed on it.
   - This also covers the spaceship-gap #3 ask that rank changes animate.
3. **Say it while the api works.** From release until the api's list lands, the Today panel shows "Re-ranking with your change…" (role=status), and the Stretch dial shows its pending ring (aria-busy).
   - Test: both are shown after a Stretch release and cleared when the list lands.
4. **No layout reads per move:** the Dial track box and the Radar's screen matrix are read once on press.
5. **Stretch's value text stays on one line** (with a `title`), so the track no longer jumps mid-drag.

**Checked after the fixes** (production build, sample mode, `SAMPLE=1`):

| Setup | Janky frames | Notes |
|---|---|---|
| 1x CPU | 0/131 Steer, 0/117 Why, 0/117 Stretch | FLIP running during the drag |
| 4x CPU | 0/128 Steer, 2/130 Why (max 33 ms), 0/133 Stretch | The 21 to 32 forced layouts are the FLIP's one read per re-order. That layout stands in for the frame's own, about 0.3 ms each at 1x. |

The Vite dev build is about 3 times slower (React dev mode), so don't judge lag from `npm run dev`.

### For the Lead to route (not my files)

- **R1 (api, the main lag): `GET /inbox` takes 2.9 to 4.1 s after every save**, and `GET /activity/summary` takes 2.9 to 4.6 s.
  - Options: return the re-ranked inbox in the `PATCH /profile` reply; or cache the inbox per profile version so the reload is cheap; or find what in `core.Inbox` costs 3 s (`lazyFits` on the cap? the vector loads?).
  - With fix 1, the drag's order now survives the reply. But "Re-ranking…" still shows for those 4 s.
- **R2 (api): let the browser preview Stretch.** Send each item's CV and target parts as dot products (e·cv, e·target, plus the subscription's cv/target dots), so `rescore` can blend by Stretch. Then Stretch could re-rank live like the spokes instead of showing a pending ring.
- **R3: dropped.** Lane jobs confirmed that `/activity/summary` depends on the weights and the threshold (summary.go:65 and :78, and the threshold is recalibrated on each save), so the web keeps reloading it. Lane jobs is making that reload cheap on the api side instead (R1, warm under 500 ms).

### Not yet measured

Real hardware with a 120 Hz mouse, and a real 300-job account. The `INBOX_N` padding repeats the same 5 jobs, which exercises sorting and rendering but not varied text.

## Stretch re-ranks live (2026-12-03, after R2 landed)

Stretch now re-ranks the list during the drag from the dots (rescore.ts rebase, exact). Production mock build, `SAMPLE=1 HEAVY=1 CPU_THROTTLE=4`:

| Drag | Frames over 16.7 ms during | Max | Worst pointermove | Rows the api's reply moved |
|---|---|---|---|---|
| Stretch | 0/134 | 16.8 ms | 1.1 ms | 0 of 7 (7/7 where the drag left them) |
| Steer spoke | 0/133 | 16.8 ms | 1.5 ms | 0 of 6 |
| Why spider | 1/143 | 33.3 ms | 1.3 ms | 0 of 6 |

The harness now skips the tour and opens Why it fits first (the page can open on Tailor, where the dials step aside), and finds the Stretch track with `:has()` since the label gained a help wrapper.

## S2 requirement pins (cover note streaming), 6x CPU, production mock build, 1512

rAF frame log from "Write a cover note" to Done (~230 frames). Pins on: 1-2 frames >25 ms, max 33.4, p95 16.8.
Same run with RequirementPins stubbed out: 1-4 frames >25 ms, max 33.4, p95 16.8. The 33 ms frames
belong to the existing streaming (StreamText word landing), not to the pins. Placement reads layout once
per finished sentence (it read layout per token in the first cut: one 49.9 ms frame, now gone).
Screens: .tsf/review/spaceship/s2-1512.png, s2-2560.png.

## S1 focus rail hover, 6x CPU, production mock build, 1512

Sweep: real mouse moves over every sentence and requirement chip, 3 passes (~370 frames a run).
- Spaceship-style per-segment background fade: 1-6 frames >25 ms a run (max 50). The cost was paint
  on the main thread, not script: no task over 5 ms in a CDP trace.
- One bar per meter with a composited scaleX transition: still 0-4 a run.
- Shipped, meters jump (no transition), rows memoised, rail contained: 1 frame >25 ms (33.3) in 8 runs,
  2,958 frames; 7 of 8 runs max 16.8, p95 16.7-16.8. Hover state stubbed out: 0 in 4 runs.
Screens: .tsf/review/spaceship/s1-sentence.png, s1-requirement.png (pin hover shades its sentence).

## S3 Dial HUD, Stretch drag, 6x CPU, HEAVY=1, production mock build (qa/lag-trace.mjs)

Old Dial (left/width per move), 3 runs: over 2/1/0 frames, max 33.4; layout during drag ~102 passes, 50-57 ms.
New Dial (one --p custom property; translate/scale in cqw; graduations static), 4 runs: over 1/2/1/0,
max 33.4; layout during drag 15-17 passes, 20-32 ms; the drops show no long animation frame (loafDuring
empty). The remaining layouts belong to the live re-rank (InboxView, lane jobs). Why spider (WhyJob, lane
jobs now): 0-1 frames of 33 ms a run, unchanged; left to lane jobs per the ownership change.
Screens: .tsf/review/spaceship/s3-dial-{light,dark}{,-drag}.png.

## Batch 2b dwell prefetch: release swap, 6x CPU, production mock build, 1512

Mock flow: write the note, pin the timeline at sentence 1, rest the pointer on Warmth (pre-write), then drag
Warmth into the pre-written band and release. rAF log from pointerdown to 1.2 s after release (~82 frames).
4 runs: 0 frames over 16.8 ms in every run, p95 16.7-16.8. Requests on release: one restore, no note stream.
(An earlier build where the sample wrote the same words at any warmth: 3 runs, 0 over.)
With the sample's text varying by warmth, before the final build: 1 frame of 33.4 ms in 3 runs.
Screens: .tsf/review/spaceship/b2-*.png.

## S4 "Add a dial" ranked by measured effect: opening the menu, 6x CPU, HEAVY=1, production mock build, 1512

rAF log from the click on "Add a dial" until the ranked list shows (~0.9 s; the inbox read starts after 400 ms
open) plus 0.5 s. 9 runs: 6 with 0 frames over 25 ms; 3 with one long frame (33-50 ms), always 40-145 ms after the
click, before the inbox read, i.e. the popover's own opening render. The same open with the ranked list stubbed
out: 1 of 6 runs with one 33 ms frame at 98 ms. The measuring itself (idle slices of at most 8 ms) never produced a
long frame. Screen: .tsf/review/spaceship/s4-add-a-dial.png; cover at 1920: cover-1920-aligned.png.

## Cover v2 part 1 (Spaceship writer): 6x CPU, HEAVY=1, production mock build, 1512

rAF log per gesture, 3 runs each. Drag the main knob through four lines and back two (about 220 frames): 2 to 4
frames of 33 ms, all in the first 100 ms after the press (audio start and the pointer taking over) but one; p95
16.8 ms. Press below the knob and hold (the pull, about 155 frames): 0 long frames in 5 of 6 runs. Double press and
hold, carry a future knob through the gate and swing it (about 310 frames): 2 to 3 frames of 33 ms, at the spawn
and the gate (knob added, HUD built, take sound); p95 16.7 ms. Before the per-frame box cache and the page's layout
boundary (contain: size layout) the same gestures had 5 to 14 long frames, one of 283 ms. Clip:
.tsf/review/cover-v2/side-by-side.webm (Spaceship sim mode left, Wavelength right, the same scripted gestures).

## Cover v2 focus boxes (fact-check reader): 6x CPU, HEAVY=1, 1512

Drawing the boxes on every word cost a layout per word: the pull went to 37 frames of 33 to 50 ms. The boxes are now
hidden while the knob moves and drawn once at rest (100 ms dwell), on new checks and on resize. After, 3 runs: drag
0 to 3 long frames (at the press), pull 0 to 4, future knob 2 to 16 frames of 33 ms (spread over the 5 s gesture,
same order as before the boxes in 2 of 3 runs); p95 16.8 ms throughout. Shot: .tsf/review/cover-v2/focus-boxes.png.

## Variant scrubber and future-knob spawn (2026-12-03)

At 6x CPU, heavy data, 1512x982, Chrome:

| Gesture | Before | After |
|---|---|---|
| Scrub variants (hold 500 ms, slide across 5 slots, 60 moves) | new | 0-1 frames over 16.7 ms, max 33 ms, p95 16.8 |
| Future knob (double press, 700 ms hold, fan, drag) | 2-16 frames at 33 ms | 2-9 frames at 33 ms, p95 16.7 |
| Drag knob | 0-3 | 3-6 |
| Pull | 0-4 | 0 |

The cuts came from a profile at 6x. `getBoundingClientRect` used 3.1 s across three gestures, called from the pointer tick and `toLayer`; `elementFromPoint` used another 0.5 s, and `scrollX` reads in `panAt` and `toLayer` forced layout. The fixes:
- Boxes are now kept until a scroll, a resize or a watched size change.
- The pointer only hit-tests when the hand moves, and never during a drag.
- The scroll offset is kept from scroll events.
- The column's padding and line height are cached.
- HUD label widths and their font are cached.
- The status line only rebuilds when a reading changes.
- The future knobs are only laid out again when the main knob moves.

The remaining 33 ms frames have no script attributed to them in Long Animation Frames (render and style only). One sits at about 650 ms, when the hold completes and the fan shows.

Screenshot: cover-v2/scrub.png (slot 3, diff against the current ending, claim check line).

## Search: first pointer move (2026-12-04, editor lane), dropped by the Lead

One-off, Search page only: the page's first pointer move is a 71-83 ms task at 6x CPU (~12 ms real); every later move or
click is 9-17 ms. Profile 19 ms, Queue 12, Jobs 15 on the same probe. Not CSS (deleting every :hover/:active/:focus/:has
rule: no change), not audio unlock (~6 ms), not overlay scrollbars, not the entrance animations, no layer change, paint
~10 ms. A script-free snapshot of the same DOM and CSS has no long task, so it is app runtime state; the time is self time
in WebFrameWidgetImpl::BeginMainFrame (48-52 ms) with no traced children. A forced full restyle before the move only
defers it (a ~52 ms task follows). Next step if it matters: a native profile (chrome://tracing cpu_profiler or
Instruments) of one first move on #/search with ?heavy=1.
