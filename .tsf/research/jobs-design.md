# Jobs page design review (2026-12-04)
Method: design-taste-frontend (hierarchy, density, motion budget), impeccable critique (Operate mode: scanability, affordance), emil-design-eng (purposeful motion, springs, interruptible, transform/opacity only). Sample mode, Chrome 1512x982 and 2560x1440. Shots: `jobs-design/{steer,why}-{1512,2560}.png`, `cover-1512.png`. Read-only; no source edited.

## 1. Sound audit
Jobs sounds live in `web/src/lib/sound/sounds.ts` (not the writer's lib/spaceship one): `words`, `step`, `ladderReady`, `rejected`, `jobArrived` only. Every one starts with `cue(name)` (engine.ts:132), which returns false when the header toggle is off (`SoundToggle`, Shell.tsx:63, stream/index.tsx:129). Audio unlock: a capture-phase pointerdown/keydown listener builds and resumes the context (engine.ts:84-104,194), so the first click is not lost. Gating is correct; the gap is coverage. The toggle's tooltip says "plays after your first click" but gives no sign of a locked context.

| Interaction | Sound now | Proposed |
|---|---|---|
| Steer spider: drag a spoke (IdleStage.tsx:96 -> Radar, FitRadar.tsx) | none (grep: no sounds import in either) | `step` tick per 0.05 crossed, pitch by weight, pan by spoke x; `bed`-style soft hum while held |
| Spoke release / commit (IdleStage.tsx:42 `commit`) | none | `ladderReady` low-gain, only if the order changed |
| Add dial / remove dial (IdleStage onAddSpoke/onRemoveSpoke) | none | `spawn` / `remove` shaped clicks (new sounds, Spaceship voices) |
| Stretch dial, mouse (Dial.tsx:42) | `step` on major graduation only, `!steps` only | keep, add `grab`/`release` latch on pointerdown (Dial.tsx:~30) and up (:46) |
| Stretch / any Dial, keyboard (Dial.tsx key handler) | none | same `step` as mouse; a11y parity |
| Stepped Dial (steps set) | silent in Dial by design; only TailorEditor.tsx:150,192 sounds it | move into Dial so any stepped dial ticks |
| List re-order during drag (InboxView.tsx:235) | `step` at innerWidth/4, 120 ms throttle | keep; pan to the row's x, pitch by rows moved |
| Job arrives (InboxView.tsx:313,339; LiveDock.tsx:97) | `jobArrived` (pitch = score) | keep |
| Tab Steer <-> Why it fits (InboxView.tsx:508, Panel.tsx:58 Tabs) | none | short `sector` click, pitch by tab index |
| Why: requirement hover/focus (FitMap.tsx hover state) | none | `step` tick pitched by fit score (0.6 = met), debounced 60 ms |
| Why: Fold open/close, "N not met", More | none | `boxHover`-style tick open, softer on close |
| Why: Keep / Skip / Mark applied (InboxView.tsx:546) | none | Keep = `ladderReady`; Skip = `remove`; Applied = two-note resolve |
| Cover note / Tailor CV opened (InboxView.tsx:403 `openTab`) | none until writer streams (`words`) | `spawn` on open, `ladderReady` when ready (TailorEditor.tsx:108 has it) |
| Rejected guard (TailorEditor.tsx:150) | `rejected` | keep |
| Toggle turned on (stream/index.tsx:136) | `ladderReady` chime | keep; if context still suspended, show a one-time "click to enable" dot |

Gaps in one line: spider, Why, tabs, Keep/Skip, Cover/Tailor entry and all keyboard paths are silent. Rule: one `useSteerSound` hook in `lib/sound/` so views never call `play` directly; gating stays in `cue()`.

## 2. Critique
Steer (steer-1512): the radar is correct but a spider with 6 floating chips is hard to read as "what moves my list". Score effect sits as three bare deltas (`ML AND AI +0.30`) far above the chart, disconnected from spokes. No live consequence is shown: the owner drags and the list on the left re-sorts, but nothing on the stage says "rank 3 -> 1". 2560: the chart is 600 px in a 1700 px stage, 60% dead hatch. Labels are tiny against it.
Why it fits (why-1512): left column is a sentence plus a wire diagram; right panel Why repeats the verdict as `Strong` plus chips plus three closed folds plus a cover preview plus a second dial radar. Two places answer "why", neither as a number. Half the stage is empty below the two cards.
Cover note path: "COVER NOTE" is a filled button (InboxView.tsx:521) but says nothing about what it does; the right-panel cover preview (CoverPreview, shown unlabelled-in-prose, ends in `Dear Hiring Manager,`) is the real teaser yet looks like a disabled textbox. The entry is a label, not a promise, and the opened writer (cover-1512) lands on a blank, mono-spaced page with 4 unlabelled controls (OWN MODEL / EXPORT / FOCUS / sound).

Top 8 fixes, most important first:
1. Hierarchy: make the score the hero. A live score ring `0.83 / bar 0.69` with animated count, on both tabs, above the chart (numbers over sentences).
2. Steer: tie each spoke to its effect. Beside the spoke label show `+0.30` as a bar that grows as you drag, and a live "rank 3 -> 1" delta chip on the selected job.
3. Steer: fill the stage. Scale the radar to container (cap by height, centre), put the three top deltas in a right rail sorted by magnitude. At 2560 use the width for the rail, not hatch.
4. Why: one place only. Left stage = the evidence (requirements vs bullets); right panel = verdict and actions only. Drop the duplicate dial radar and "More reasons" folds from the right.
5. Why: replace the sentence "2 of 5 requirements..." with a `2/5` count-up and a met/unmet segmented meter; fit word on each line becomes a 0 to 1 bar; unmet shown inline, not behind "3 not met".
6. Cover entry: relabel `COVER NOTE` to a verb pair, e.g. `WRITE NOTE`, with a shimmer on first view, and a 3-line live-typed preview under the job title that opens the writer on click. One entry, not two.
7. Sound: close the gaps in section 1 (spider, tabs, Why hover, Keep/Skip, keyboard).
8. Motion honesty: every change (drag, tab, job switch) animates via transform/opacity at 160-240 ms `--ease-out`, interruptible; no layout-driven motion. Respect `useReducedMotionPref`.

## 3. Redesign proposal (one system, "Console")
Principle: the middle panel is an instrument. The tab pair stays (Steer / Why it fits) but both share a header strip: score ring, bar, rank. Labels at most 3 words; detail behind existing `Help` "?".

Middle panel, Steer: radar left (60%), right rail "TOP MOVERS" as animated bars (spoke, delta, count-up). Dragging a spoke: its bar and the score ring tween; the list rows slide (FLIP, transform only). Release plays a settle spring (stiffness 300, damping 30, per emil).
Middle panel, Why it fits: top = requirement meter (segmented, one segment per requirement, filled by score, count-up `2/5`). Below, the existing FitMap two-column wires but lines draw on with stroke-dashoffset (once), hovered line thickens, others dim (already so at FitMap opacity 0.08). Unmet rows show a red hatch and the nearest bullet suggestion ("Add to CV" is future).
Why panel (right): verdict word, three number chips (CV 0.41, Dials +0.20, Bar 0.69) as `CountUp`, Keep / Skip / Posting. No folds of prose; `?` opens the maths.
Cover entry: header button reads `WRITE NOTE` with a one-off `ShinyText` sweep and a pulsing dot while the application is ready; the right panel's preview becomes a `TextType`-style typing sample of the note's first 2 lines, captioned `Cover note · click to edit` with an arrow glyph. Opening the writer uses a shared-element grow (clip-path inset, 220 ms) from that preview, so the path is visibly "this card becomes the editor".

React Bits-style components to port (MIT, reactbits.dev / DavidHDev/react-bits; copy source into `web/src/components/fx/`, keep the licence header and add to `web/NOTICE`, no dependency; strip to plain CSS/rAF, no GSAP or three.js):
| Component | Where | Notes (GPU-cheap) |
|---|---|---|
| CountUp | score ring, `2/5`, deltas, Why chips | spring on a ref, writes textContent, 0 renders; pause when hidden |
| ShinyText | `WRITE NOTE` label, first-visit only | CSS background-position on a gradient clip; `animation-iteration-count: 2` |
| TextType / DecryptedText | cover preview and verdict word | steps at 30 ms/char reusing `sounds.words` ticks; stops at idle |
| SpotlightCard | requirement cards and cover preview | one CSS var `--mx/--my` set on pointermove; radial-gradient only, opacity layer |
| AnimatedList / Stack | list-row reorder, requirement entrance | FLIP via transform, 40 ms stagger, max 8 items animated |
| GradualBlur or FadeContent | Why panel swap on job change | opacity/transform 180 ms; replaces `swap-in` where heavy |
| Dot/Grid background (existing IsoGrid kept) | none new | do not add canvas backgrounds; the hatch is enough |

Budget: no backdrop-filter, no blur on large areas, no WebGL; at most 2 live-animated layers on screen; will-change only during a drag; all effects read `prefers-reduced-motion`.

## 4. Acceptance checks
- Sound: with the toggle on and after one click, each row of the section-1 table makes a cue (assert via `heard` in engine.ts:74); toggle off -> zero cues; keyboard on Dial emits the same cues as mouse. Vitest per interaction.
- Readability: every label on Steer / Why / Cover entry is at most 3 words; detail lives behind a `?`; no sentence above 12 words on either tab.
- Steer: dragging a spoke updates ring, delta bar and list order within one frame; Playwright shows rank chip changing; at 2560 the radar fills at least 70% of stage height.
- Why: one verdict surface; no duplicate radar in the right panel; `2/5` and fit bars match `requirement_fit` data (no hardcoded lists, driven from `it.requirement_fit`).
- Cover: a first-time user, no prompt, finds and opens it in under 5 s (click the preview or `WRITE NOTE`); preview text is the real note's first lines.
- Perf: Chrome trace at 6x CPU throttle during a spoke drag and a tab switch: p95 frame <= 16.7 ms, no long task over 50 ms, no layout in the animated frames (only transform/opacity).
- Reduced motion: all effects collapse to instant state changes; contrast AA on the new bars and chips.
- Attribution: each ported file carries the MIT header; `web/NOTICE` lists them; `package.json` unchanged.
