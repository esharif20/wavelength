# Cover feel 3: the owner's live recording (2026-12-06 ~17:27Z, live 3b2d0a7)

Evidence is in `.tsf/research/cover-recording-1206.md`. Read it first. Never use the owner's frames or text. Use fictional fixtures only.

The owner said the editor is "not as premium and polished as Spaceship". Everything below happened on their live account, not in sample mode.

## Rule for this lane: test the owner's real conditions

Every cover-feel-2 shot reads "Sample note, no model", so nothing tested the failure the owner hit. Add a mode to `qa/cover-feel.mjs` where `/cover/lookahead` answers **429 `fast_unavailable`**. Every check below must pass in that mode as well as the normal one.

## A. Holding by accident (owner: "you naturally hold down… pressing it without meaning to")
- **Restore upstream's gesture:** vectors open on a **double press, then hold** (100 + 400 ms, `secondPressWithin`; see parity §4, upstream `main.ts`). A single press-and-pause must never open the fan, because a single press is a drag.
- **Make vectors discoverable without the gesture.** A small `+ vector` chip sits by the knob and opens the same fan. The first-time hint names both: "Drag ⊙ to write · double-press and hold for a vector".
- **Dragging the knob never selects page text.** While the knob is pressed or dragged, set `user-select: none` on the stage and clear any selection that started from the knob. A selection that began on the knob must never become an emphasis box.
- **Tests:**
  - Playwright press, pause 600 ms, then drag: the fan stays closed, the letter scrubs, and no text is selected.
  - Double press then hold: the fan opens.

## B. "No options yet", and no boxes, when lookahead is refused
- **The fan always has options without a lookahead.** Use the job axes from `/cover/axes` (already 200) plus the static catalogue dims. Lookahead only reorders or enriches them. Delete the "No options yet" state.
- **Automatic attention boxes fall back to `/cover/links`** (bge, unmetered, 200 throughout) when lookahead is refused or not back yet. The boxes are the phrases with the highest links score in the last 2 sentences.
- **Back off after a refusal.**
  - After a 429 `fast_unavailable` from lookahead, stop prefetch lookaheads for this letter until the page reloads. A reveal (a double-click on the knob) may still try once.
  - Never send two lookaheads for the same text. Today they go in pairs, every 1–2 s.
- **Tests:** vitest for the fallback dims and boxes, and for the backoff (one refused call, then silence while scrubbing).

## C. Dragging forward after a drag-back writes nothing (client bug)
- **The bug.** In the recording, after dragging back to the first line, the web sent **no `/stream`** for 25 s of forward drags and holds. Only axes, links, realize, check and lookahead were sent.
- **Find the state that drops the write.** Suspects:
  - a discarded future with no write request issued;
  - a guard on "cached text exists";
  - Focus mode;
  - the refused lookahead blocking the rest-regenerate path.
- **The rule.** Whenever the knob rests (100 ms) with no future text, a write (`/stream`) starts from the knob, as upstream does.
- **Failing test first.** Fake a lookahead 429. Scrub back to line 1, then drag forward. A `/stream` must go out and text must appear.

## D. Layout: nothing floats or crosses the text
- **Parked vector labels anchor to the knob,** as upstream: a compact stack beside the knob in the right gutter, never over letter text and never in empty space far away. In the recording a label masked words in line 1 at 13 s.
- **The red vertical guide rule** may show only while the fan is open, and never across text lines. Today it ran through the whole letter.
- **Keep the knob and fan in view.** When the knob is within 280 px of the viewport bottom, scroll the knob and its fan into view (smoothly, once per gesture). The fan was clipped by the screen bottom at 26 s.
- **Tests:** Playwright checks at 1280×720 and 1512×900 with the knob on the last visible line:
  - the fan is inside the viewport;
  - no label rect intersects a text line rect;
  - no rule crosses text while the fan is closed.

## E. Show what drives the text while it generates (owner: "the IDE thing… you can see it contributing")
- **While a pass streams**, each new sentence briefly shows which lead or vector it answers to:
  - the source box pulses and its line to the knob brightens;
  - the rail meter for the new line fills live, from the links score of the new sentence against each active lead (no model call);
  - the vector's label beside the knob ticks up as the realize `p` comes in.
- **After the pass**, keep a quiet trace: hovering a sentence highlights the boxes and vectors it scored highest against, and the reverse (the hover already focuses the rail).
- **Tests:** vitest for the mapping from sentence to source. Shots: mid-stream with a box pulsing, the rail filling and the label ticking.

## F. Letter quality seen in the recording
- **The repeat guard trimmed 6–8 sentences per steered pass,** so the model keeps restating the letter. Put the already-written body's claims in the prompt as "ALREADY SAID (do not restate)". When the guard trims, take the next distinct CV evidence instead. Pytest with a fake LLM.
- **Seam glitches.** A regeneration joined mid-sentence produced "This I …" and "… and This setup …". When the knob sits mid-sentence, regenerate from the sentence start, or lowercase and join cleanly. Pytest.
- **Paragraphs:** at most about 90 words each; split at a topic change.

## Verify
- `make test-py test-web`.
- `qa/cover-feel.mjs`, normal and with lookahead refused (A to E).
- Parity replay, the cost tally (no new metered calls; links and axes only), and the 6x scrub p95.
- Shots under `.tsf/review/cover-feel-3/`.

## G. Premium polish (from .tsf/research/cover-vs-spaceship-premium.md; read it for upstream values)
1. A 1px ink-2 line runs from each box's underlined keyword to the knob, in orange for the box under the hand. Verify this against upstream `connections.ts` before building.
2. Rail meters flash the gained or lost segment in #ff5a1f, then fade it to grey over 450 ms (`data-gained`/`data-lost`, as upstream).
3. The rail box ledger: a bracket for each box, then rank and relevance (`1 .36`), with ".." pulsing while it measures.
4. Parked labels sit by the knob, then glide to the realising line over 600 ms (upstream `margin-pins.ts`).
5. Orange discipline: one accent (orange) for the active element and ink greys for the rest. No red or blue sentence tints, and no native selection blue.

## Owner override (2026-12-06 ~18:00Z): the controls are exactly Spaceship's
- **Every gesture on the letter, knob, boxes and fan matches upstream:** the same gesture, thresholds, timings and order. The source is `/private/tmp/claude-501/-Users-eshansharif-dev-projects-proximity-sensor/01d1f548-abd3-45b1-879b-530d023a4fde/scratchpad/spaceship-src/src/text/` (`main.ts`, `hold.ts`, `drag.ts`, `attention-knobs.ts`, `future-knobs.ts`).
  - Vectors: double press within 400 ms and 8 px, then hold (100 ms + 400 ms sweep).
  - Fan: 24 px dead zone, 96 px gate, ±60° sets the value, 0–200 px sets the strength.
  - Boxes, knob drag, and double click on the knob: exactly as upstream.
- **This replaces A's `+ vector` chip,** which is dropped. Any knob or letter control we added that upstream lacks is removed, unless it is the only way to reach a Cover-only feature. In that case it moves to the toolbar, off the letter.
- **Add a test** that asserts each upstream constant equals ours.
