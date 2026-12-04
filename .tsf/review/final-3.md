# final-3: UI/UX review, identity pass

Read-only review. No source edited.

**Evidence used**
- After shots I opened (`identity/after/`): 1512 jobs, cover, pipeline, tailor, closed, profile, queue and search; 1024 jobs, cover and search; 1920 cover; 2560 jobs.
- My own run of the default mock (`web/mock.html`, Vite on :5237, real Chrome, tour pre-dismissed). Shots are in `.tsf/review/final-3/`:
  - 1512: first load at 0.8 s and 3.8 s, the radar tab, the cover note at 0.8, 2.5 and 6 s after "Write a cover note", the cover after dragging the knob, and the cover while holding below the knob.
  - 1024 and 1280 jobs.
  - A 1920 jobs shot was captured but I did not look at it.
- Not viewed: 1440, 1728, the before shots, dark theme.
- **Tree caveat:** the file:line references below are from the main checkout (`c506f9f`). The after shots look like they came from `.tsf/lanes/ui/web` (different header and data), and IdleStage, LiveDock, SpaceshipWriter, JobsTour, CoverNote and index.css all differ there. Re-check the line numbers in that lane before fixing.
- **Frame rate:** measured only at 1512 in Chrome, with no tour on screen.
  - Jobs page, idle: 60.5 fps, no frames over 34 ms.
  - Cover note about 9 s after "Write", probably after streaming had finished: 60.4 fps.
  - Not measured: frame rate during streaming, during a knob drag, or at 2560.
- **Not exercised:** Focus, the future-knob fan, the scrubber popover. The "hold below the knob" shot looks the same as the drag shot. That is inconclusive, not a bug.

## 1. Score: 25 / 40 (Acceptable)

Rubric: impeccable `critique` (Nielsen's 10 heuristics, 0 to 4 each). interface-review has no scoring and is scoped to a diff, so it was not used for the number. Its checklist ideas (missing states, consistency across sibling surfaces) were applied to the findings.

| # | Heuristic | Score | Key issue |
|---|---|---|---|
| 1 | Visibility of system status | 2 | The Live dock says YOU 0 / ABOVE BAR 0 next to "6/8 picked today" and 8 cards. Hops show "–" until traffic arrives. |
| 2 | Match with the real world | 2 | "bar", "stretch", "embedder", "steer 0", "+warmth". "press below the knob and hold, or drag it, to read" |
| 3 | User control and freedom | 3 | Close X on cover and tailor, skip reasons, tour Skip, keyboard moves in the queue |
| 4 | Consistency and standards | 2 | The dial-weight readout is an inline row at 1024/1512 but a floating card at 1280/2560. Two cover paths (writer and handoff) stack in one panel. Filled, outline and ghost buttons are mixed with no clear rule. |
| 5 | Error prevention | 3 | Mail suggestions need Confirm. Delete my data is kept apart. |
| 6 | Recognition rather than recall | 2 | Nothing shows the spider is draggable. Knob gestures (double-click-hold, V) live only in an aria-label. |
| 7 | Flexibility and efficiency | 3 | Arrow keys in the queue, V for alternative endings, Focus |
| 8 | Aesthetic and minimalist design | 2 | Why, Queue, the cover handoff and the tour are all sentence-heavy. Large dead areas in the dock and the cover canvas. |
| 9 | Error recovery | 3 | Inline "No PDF… Try again" |
| 10 | Help and documentation | 3 | "?" affordances and the tour exist, but the tour is forced (see F4) |

### The three headline features on first load

1. **Spaceship-style AI writing: not obvious, two clicks away.**
   - Nothing about live writing shows on the Jobs screen. You have to click Cover note, then Write a cover note.
   - At 6 s the panel shows the letter's header and an empty body behind a 14 px knob and a 10 px hint.
   - Dragging the playhead feels good: sentences appear with green and red claim boxes. You only find that out by reading the hint.
2. **Semantic pub/sub steered by dials: visible, but reads as a chart, not a control.**
   - The spider owns the centre at 1512 and wider.
   - Nothing says "drag me", and nothing links it to the jobs list.
   - At 1024 and 1280 the bottom half is clipped.
3. **The distributed system made visible: visible and moving.**
   - The pipeline packets animate, and hop times (139 / 30 / 7 ms) appear after about 3 s.
   - The counts contradict the jobs list on the same screen.
   - The dock is half empty. After the replay it goes still, and the matcher-to-you hop stays "–".

## 2. Findings (ranked by impact on the three features, then responsiveness)

**F1: the cover writer is not on the first screen and opens to a blank page (COVER).**
- Where: Jobs at 1512 and every other size; my mock run plus the after cover shots.
- What's wrong:
  - The first screen shows only a "Cover note" button.
  - After two clicks, the writer at 0.8 to 6 s shows the letter header, a blank body, and the hint "press below the knob and hold, or drag it, to read" (`web/src/components/cover/SpaceshipWriter.tsx:278`).
  - The playhead never moves on its own, so the "real-time" feel depends on the user reading a 10 px sentence.
- Fix:
  - On open, auto-advance the playhead at reading speed while the stream arrives. Stop as soon as the user grabs the knob, and delete the hint.
  - Better still, show a live mini-writer (the first sentence streaming) inside the Jobs centre panel so the feature sells itself on load.

**F2: the Live dock contradicts the list on the same screen (LAYOUT).**
- Where: Jobs at every size; after shots at 1512 and 2560, and my mock run.
- What's wrong:
  - The pipeline ends YOU 0 with ABOVE BAR 0 (shots: TODAY 2 / ABOVE BAR 0; mock: 4 / 0).
  - Directly beside it the list says "6/8 picked today" and shows 8 cards.
  - The matcher-to-you hop is always "–" (`LiveDock.tsx:395` draws "–" when the value is null).
  - In the after shots every hop is "–", so the dock looks dead.
  - Counts come from `blipsOf(items, activity.events, day)` (`LiveDock.tsx:32`): only today's event replay, not what the inbox holds.
- Fix:
  - Make YOU equal the inbox's delivered count for the same window. Label the window ("today") the same in both places.
  - Keep the last known hop time instead of "–".

**F3: the spider is clipped at 1024×768 and 1280×800 (LAYOUT).**
- Where: Jobs; after shot at 1024, my 1024 and 1280 shots.
- What's wrong:
  - The bottom spokes (SECURITY and ML AND AI, or DATA PLATFORMS and COMPILERS in the shots) and the "+ Add a dial / Fine-tune" footer fall below the stage and need an inner scroll.
  - Cause: `IdleStage.tsx:12` sets `MIN_W = 640`, and line 86 does `w = max(fit, min(cw-24, MIN_W))`. That forces 640 px even when the height-bound `fit` is smaller.
- Fix:
  - When the stage is height-bound, use `fit` and drop the floor (or a floor around 360).
  - At heights of 800 or less, also shrink the Live dock (see F8).

**F4: the first-visit tour blocks the identity moment (LAYOUT).**
- Where: Jobs at 1512; my mock run (3.8 s shot).
- What's wrong:
  - `JobsTour.tsx:64` starts the tour 700 ms after load. It dims the whole screen and shows a 30-word card: "Every job here fits your CV and your rules. The best match is on top; pick one to see why."
  - The first thing a visitor reads is a modal, not the spider, the pipeline or the writer.
- Fix:
  - Do not auto-start; leave "Take the tour" in the header.
  - If a first-run cue is wanted, pulse the three areas once with a 1 to 2 word label each.

**F5: the cover panel is dominated by the text-heavy handoff (COVER).**
- Where: Jobs → Cover note at 1024, 1512 and 1920 (after shots).
- What's wrong:
  - `CoverNote.tsx:66` renders `CoverHandoff` next to `SpaceshipWriter`.
  - Before writing: a two-line explanation, four equal-weight outline buttons (Copy for Claude, Copy for ChatGPT, Set your prompt, Steer with the spider), a sentence about the clipboard, an empty paste box, and two disabled buttons. Roughly 60% of the panel is empty hatching.
  - After writing, the whole handoff block is still stacked below the letter.
- Fix:
  - Make the writer the panel.
  - Collapse the handoff into one "Own model" ghost button, with a popover holding the copy and paste flow and the sentences behind "?".

**F6: the writer's live HUD is illegible (COVER).**
- Where: Cover writer at 1512; measured in my run.
- What's wrong:
  - The status line ("21 w/s", "52 ms", "steer 0", "+warmth +technical +length") is 9 px at 40% opacity ink, measured.
  - `--hud-size: 10px` (`index.css:871`) and `.sp-hint` (`index.css:930`).
  - The main knob is 14×14 px.
  - These are exactly the signals that say "the AI is writing live", and they are the faintest thing on the page.
- Fix:
  - Raise `--hud-size` to 12 px. Put numbers in full ink-2 and use `--hot` while streaming (`.sp-status[data-streaming]` already exists).
  - Give the knob a hit area of at least 28 px with a pseudo-element.

**F7: the cover canvas wastes width and height (COVER).**
- Where: Cover writer at 1512 (mock) and 1920 (after shot).
- What's wrong:
  - The letter page is about 880 px wide, left-aligned in a 1140 px column (at 1920, about 600 px of empty hatching on the right).
  - The letter has a fixed tall page, so about 300 px of blank sits between the body and "Kind regards".
- Fix:
  - Centre the page, and put the future-knob fan / Focus rail (`FocusRail.tsx`) in the right gutter.
  - Let the sign-off follow the body instead of sitting at the page bottom.

**F8: the Live dock is mostly dead space (LAYOUT).**
- Where: Jobs at 1512 and 2560 (after shots).
- What's wrong:
  - At 1512 the pipeline row sits in the lower half of a 290 px dock, with about 90 px empty above it.
  - At 2560 the dock is about 430 px tall, about 80% empty, and the stats column floats at mid-height.
- Fix:
  - Cap the dock height around 200 px, vertically centre the row, and give the height back to the spider.
  - Or fill it with a per-hop throughput sparkline so it keeps moving after the replay.

**F9: the spider does not read as steerable (LAYOUT).**
- Where: Jobs at 1512 and 1024.
- What's wrong:
  - There is no grab cursor, handle or hint that the dots drag.
  - "+ Add a dial / Fine-tune" is visible at 2560 but off-stage at 1512 and 1024.
  - The weight readout changes form by size: an inline row at 1024/1512, a floating card at 1280/2560 (the `corner` logic at `IdleStage.tsx:82`).
  - It is not visibly linked to routing: dragging does not show jobs moving in the list.
- Fix:
  - Use a grab cursor and enlarge the dot on hover. Show "drag" once.
  - Pin "Add a dial" in view at every size and pick one weight-readout form.
  - On drag end, flash the cards whose rank changed.

**F10: the Why panel is sentence-heavy, with the bottom half empty (LAYOUT).**
- Where: Jobs at 1512 and 2560 (after shots).
- What's wrong:
  - "Your CV fits the requirements strongly", "It is close to the role you aim for", two quoted "Not checked: …" lines, "Matches your interest: compilers": about 15 lines of prose.
  - At 1512 the panel is empty below POSTING (about 300 px).
  - Skip expands into 8 buttons (my run).
- Fix:
  - Reduce it to 2 or 3 chips (fit, eligibility, interest), with the quotes behind "?".
  - Use the free space for the mini spider the cover mode already shows there.

**F11: the Queue page is text-heavy (LAYOUT).**
- Where: Queue at 1512 (after shot).
- What's wrong:
  - Four instruction sentences: "Jobs you keep land here…", "Drag a card, or focus it and use the left and right arrow keys.", "Your mail suggests these. Nothing changes until you confirm.", "1 email not read yet (daily budget)…".
  - The CLOSING SOON banner is one run-on sentence.
- Fix:
  - Put the instructions behind "?" and turn closing-soon into one chip per job.

**F12: Search results clip text and cramp at 1024 (LAYOUT).**
- Where: Search at 1512 and 1024 (after shots).
- What's wrong:
  - The snippet is cut mid-word ("you want to lea" at 1512, "uses R" at 1024) by a hard column edge with no ellipsis.
  - At 1024 titles truncate to two words ("Backend Engineer…") because three columns plus the left query panel share 1024 px.
  - The sort segment has an odd-width, empty-looking "PAY" cell.
- Fix:
  - Truncate the snippet with an ellipsis, or let it wrap.
  - Below 1280, collapse the query panel into a top bar so results get the width.
  - File: `web/src/components/jobs/SearchView.tsx`.

**F13: the header is cluttered (OTHER).**
- Where: header at 1512 (my run).
- What's wrong:
  - "dev-user@dev.local · allowlisted · 0123c87 · Sound on, click to hear" plus three icons.
  - "Sound on, click to hear" is a sentence in the header (`web/src/components/stream/index.tsx:139`).
  - Nine items compete with the four nav tabs.
- Fix:
  - Leave the speaker icon alone, with a tooltip.
  - Move the account, allowlisted and build hash into one account menu.

**F14: job cards are chip soup (LAYOUT).**
- Where: Jobs list at every size.
- What's wrong:
  - Up to 7 chips per card (STRONG, HAVE A CHANCE, JUNIOR, LARGE, ⊕, KEPT, 2 D LEFT), wrapping to 2 or 3 rows, so card heights vary.
  - "uses Rust, which you want to learn" repeats on every card.
  - The 2560 card adds a "first seen 7 h ago, reached you in 3.7 s" line. That latency is good identity evidence, but it repeats "7 h ago".
- Fix:
  - Show at most 3 chips (score band, eligibility, deadline). Show the rest on hover or select.
  - Replace "7 h ago" with "3.7 s" so the latency line does the work.

**F15: Profile's centre is a static text dump (LAYOUT).**
- Where: Profile at 1512 (after shot).
- What's wrong:
  - 26 bullets as plain text.
  - A red error sentence sits in the tab bar ("No PDF: The sample CV has no PDF. Showing what we read. Try again").
  - About 80 px of empty space before "Delete my data" in the left column.
  - Low impact on the three features, but it is the most "useless panel" looking screen.
- Fix:
  - Make the error a small status chip.
  - Show the bullets with their spider-axis tags, so Profile also feeds the routing story.

## 3. Quick wins (under 30 lines each)

1. **`IdleStage.tsx:86`**: when height-bound, use `w = fit` (or floor at 360). This fixes the spider clipping at 1024 and 1280 (F3).
2. **`JobsTour.tsx:64`**: remove the auto-start timer; keep the tour on "Take the tour" only (F4).
3. **`index.css:871` and `.sp-status`**: `--hud-size: 12px`, status numbers in full ink-2, `--hot` while streaming (F6).
4. **Knob hit area**: a `.knob.sp-main::before` with `inset: -8px`, giving about 30 px (F6).
5. **`LiveDock.tsx:395`**: keep the last non-null hop time instead of drawing "–" (F2, part).
6. **`CoverNote.tsx:66`**: render `CoverHandoff` collapsed (a `<details>` or a popover button) once the writer has started (F5, interim).
7. **`stream/index.tsx:139`**: remove the "Sound on, click to hear" text and keep the icon with a `title` (F13).
8. **`SpaceshipWriter.tsx:278`**: replace the hint sentence with a one-shot nudge animation of the knob (F1, interim).
9. **SearchView snippet cell**: `truncate` or `text-ellipsis` on the "uses Rust…" span (F12).
10. **Live dock**: cap the height and centre the pipeline row vertically (F8).
