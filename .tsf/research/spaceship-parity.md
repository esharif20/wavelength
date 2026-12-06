# Spaceship parity: upstream vs Cover (build brief, 2026-12-06)

**Sources and tags.** [V] means read in source or seen in a run this session. [E] means an estimate.

- **Upstream.** `chuanqisun/spaceship` @ `e567943` (MIT), `src/text/*.ts` and the `index.html` CSS. The hosted sim at chuanqisun.github.io/spaceship was driven with Playwright through the owner's 5 gestures. Script: scratchpad `parity/up.mjs`.
- **Ours.** `main` @ `3777793`. Driven at `mock.html?as=owner#/jobs`, then "Write note": the sample store, fictional data, no model and no account. Script: `parity/ours.mjs`.
- **Screenshots.** `.tsf/review/spaceship-parity/up-*.png` and `ours-*.png`.
- **Prior notes overridden.** The "don't port" and "not applicable" verdicts in `spaceship-reuse.md` §1 (main.ts buffer and dwell, attention boxes, future knobs as our dial) are overridden: the owner now wants upstream behaviour first.

## 0. Top findings
1. **Gesture 1 is inverted.** Upstream drops the text past the knob on a drag back (`main.ts:201` `discardIfBehindRest`) and writes a new continuation when the knob has been still for 100 ms. Ours keeps it (`writer.ts:271`, "dragging back only reads"). In the run, forward again showed **identical** text; only the "Write on" chip rewrites. [V]
2. **Gestures 2, 3 and 5 do not exist in Cover.**
   - Not ported: the left rail, attention boxes, keyword relevance, realisation tracking and margin pins (`writer.ts:5`, `futureknobs.ts:3-6`).
   - `FocusRail.tsx` is orphaned. Only `CoverWriter.tsx:417` mounts it, and only `test/cover.test.tsx` imports `CoverWriter`.
3. **Gesture 4 is a different feature.**
   - Cover passes `dimensions: []` (`SpaceshipWriter.tsx:822`), and the hold opens the **spokes** fan (CV material).
   - Choosing a spoke replaces paragraph text, and no knob stays: there were 0 `.future` after the drop [V].
   - There is no strength, no dimension menu and no vector.
4. **Upstream's menu is not live-generated.**
   - `live-dimension.ts:10-20` picks 5 of a fixed 9-axis story catalogue; only `focus` gets generated options (the story's characters).
   - The owner remembers it as contextual. That is a step beyond upstream, so it is the owner's call (§6).
5. **Cancelled Cerebras streams are charged their worst case.**
   - `fast.py` `settle()` falls back to `worst` (prompt bytes counted as tokens, plus `max_output` = 1400 for `note`) when the stream is closed before its usage chunk.
   - Upstream cancels often: 4 of 12 generations in 28 s in the run.
   - At upstream cadence, cancelled streams are 6.5p of the 21.0p that upstream's own calls cost in a session: about 30% (§5).
6. **Cover's own rest calls already cost about as much as upstream's whole cadence.**
   - `spokes` fires 600 ms after each rest, and `variants` (endings) fires after 1.2 s; both were seen in the sample run.
   - With gesture 1 at parity, every scrub rewrites the text past the knob, so both fire again after every scrub.
   - Together that is 28.8p a session, over a user's 26.9p day.

## 1. Fixed constraints (the target must keep all of these)
- **CV text never goes to Google AI Studio.** Upstream's three Decisions calls (`gemini-decision-1`, `generativelanguage.googleapis.com`) are replaced:
  - influence: **bge**;
  - relevance: **bge**;
  - realisation: **Cerebras**, redacted through `fast.redact`, via `Gate.stream`.

  Gemini stays Vertex EU only (`llm.py:4`).
- **A letter is finite (80 to 300 words).**
  - `BUFFER_WORDS=300` means "the rest of the letter". Top-up stops once a pass ends on its own (`writer.ts` `isComplete`).
  - The knob meter `--buffer` is full at the letter's end.
- **These stay:**
  - claim checks (`POST /cover/check` 3 s after a rewrite settles, `SpaceshipWriter.tsx:87,1014`);
  - draft guards (`_guard`, `_unslop`, no half sentence via `rollBack`);
  - lock floor;
  - letter metering (`_take_letter`: a draft from an empty prefix is one letter, 15 a day).
- **60 FPS at 6x CPU.**
  - No React render per token or per pointermove.
  - The new rail, boxes, links and pins are imperative DOM, CSS Highlight and SVG inside `lib/spaceship`, driven from `writer.ts` like `main.ts`.
  - React sees only counts. Today `onText` sets state on an empty/non-empty flip, and calls `measureMargin` (a 120 ms debounce) once per paragraph change; keep it no busier.
- **Proposed here, not one of the owner's constraints: small Cerebras calls never fall back to Gemini.** That covers attention, menu and realisation: a refusal means "skip, show the last value". Only `note` keeps its Gemini fallback.

## 2. Module table (upstream `src/text` → ours)
Status: **same** / **on purpose** (declared in our port header or the owner's ask) / **drift** (undeclared) / **missing**.

| Upstream | Ours (file:line) | Status | What to reproduce exactly |
|---|---|---|---|
| hold, drag, caret, words, segments, story-layout, text-offsets, links, fan-axis | `lib/spaceship/{hold,drag,caret,words,segments,storylayout,textoffsets,links,fanaxis}.ts` | same (links and fanaxis use `pageScroll()`, on purpose) | n/a |
| layout.ts (pretext) | `layout.ts:1-4` greedy wrap, hard breaks kept | on purpose | n/a |
| pointer.ts | `pointer.ts:1-4`, scoped to `root` | on purpose | `RANGE_PX` 120, `PULL_RATE` 2.5 and the rest are unchanged. `zoneAt` must add `"box"` again (main.ts:368) once boxes exist |
| future-hud.ts | `futurehud.ts` | drift (header says "unchanged", but there is a width cache and a `best` marker) | Fix the header only; the visuals are equal |
| status-line.ts | `statusline.ts:1-6` | drift | The `box`, `steer` and `pin` zones (status-line.ts:29). Ours has steer and calls only |
| text-stream.ts | `textstream.ts:13` `Steering = {controls}` | missing `leads` | `Steering = {leads, controls}`; `regenerate(count, trigger, steering)` as is |
| main.ts | `writer.ts` (1205 lines) | drift and missing | (a) the discard on drag back; (b) the dwell prefetch of boxes and menu after streaming; (c) a double click on the knob expands/collapses boxes; (d) `refreshRail`; (e) the double press-hold; (f) our autoplay starts a new draft playing, and a saved letter opens with the knob at its end (on purpose). Upstream starts at word 0 with the text hidden. Detail in §3 |
| completion.ts / live-completion.ts | `SpaceshipWriter.tsx:949` → `/cover/stream` mode `note` + prefix → `cover.py:431` `prompt()` | diverged | Add `KEY PHRASES` (`before[keyword]after`) and `CONTROLS` (`name: value (options) (slight\|moderate\|strong)`) blocks from `live-completion.ts:84-99`. Today the prompt carries only dials, themes and lean |
| future-knobs.ts | `futureknobs.ts:3-6,90` | diverged | `source` menus with `preload` and `MENU_LOADING_GRACE_MS` 60; `follow`, `tracking`, `pin`, `park`, `REALIZED_CONFIDENCE` 0.8; knobs that stay; `onChange` on pin |
| dimension.ts | `dimension.ts:9` (no `leads`) | missing `leads` | `DimensionContext = {text, leads, taken}` |
| live-/simulated-dimension.ts | none (`dimensions: []`, `SpaceshipWriter.tsx:822`) | missing | 1 call per menu: `MENU_SIZE` 5 from the catalogue, `focus` filled from the text, temperature 0.3. Fill from the catalogue when the model garbles. Sim: 150 ms, 6 fixed axes |
| attention.ts, attention-knobs.ts | none. Nearest: the emphasis boxes (`SpaceshipWriter.tsx:1200`) | missing | See the attention row below |
| live-/simulated-attention.ts | none (`gist` mode is a different job) | missing | 1 to 3 verbatim phrases of 2 to 8 words with the `[keyword]`, mapped by `boxFromLine`; max 3; temperature 0.3. Sim: 3 to 5 boxes, ±3 words, 100 then 50 ms |
| connections.ts, influence.ts, live-/simulated-influence.ts | none in Cover (`FocusRail.tsx` is orphaned) | missing | See the connections row below |
| left-rail.ts | none | missing | See the rail row below |
| keyword-relevance.ts, live-/simulated-relevance.ts | none | missing | `REQUEST_DELAY_MS` 300; cache by (tip, lead) of 500; shows the last score while measuring ("··"); the pointer label `box .82` |
| realization.ts, realization-tracker.ts, live-/simulated-realization.ts | none | missing | `REQUEST_DELAY_MS` 300; `MAX_SENTENCES` 20; `CONTEXT_SENTENCES` 3; cache by (control, sentence) of 1000; complete sentences after `origin` only |
| margin-pins.ts | none | missing | `placeInRightMargin` (`GAP_PX` 8, stacked by anchor y); the `pinned-sentence` highlight on hover; a pin is removed when the knob moves back before its sentence |
| live-mode.ts | n/a | on purpose | Server holds the keys; the mock site is "sim" |
| sound/* | `lib/spaceship/sounds.ts` | cues present (not diffed) | Wire `boxRevealed`, `boxGrab/Hop/Drop/Create`, `menuLoading/Ready/Failed`, `realized` and `pin`, now unused on Cover |

Details for the long rows of the table:
- **attention.ts and attention-knobs.ts.**
  - `startAttention` replays its buffer.
  - Shading uses the 5 `::highlight(attention-shade-N)` levels by coverage.
  - Each keyword is underlined, with a link to the knob.
  - Selecting text makes a box: keyword = the middle word, `boxCreate`.
  - Dragging a box hops the keyword to the nearest word: `boxHop`, then `onChange`.
  - A double click deletes the box.
  - A box is dropped when the text no longer reaches it.
- **connections.ts.**
  - Delays: `BOX_DELAY_MS` 150 and `TIP_DELAY_MS` 400.
  - `MAX_SENTENCES` 20; cache of 50; the last connection is kept until the new one arrives.
  - Tip: the complete sentences before the knob against the complete sentence after it.
  - Box hover: the sentences around the phrase.
- **left-rail.ts (the rail).**
  - One row per line, numbered on row 1 and every 5th.
  - A 10-cell meter with `litOf` = 1 + round(s·9).
  - Strengths go through `withContrast` (an s-curve of 2.5 when the range is over 0.1).
  - Each step takes `STEP_MS` 30 in one rAF loop, with an orange `TRACE_MS` 60 and `--settle` 300 ms.
  - Box brackets notch at the keyword; there is a rank and a numeral count-up.

## 3. Gesture-by-gesture diff (observed in the runs)
| # | Upstream (sim run) | Ours (sample run) | Reproduce |
|---|---|---|---|
| 1 Knob back and forward | Drag forward: ¶68 +332. Drag back: ¶15 **+0** (truncated in the drag). "generation 2 start by buffer low after 15 words" was logged within about 0.15 s of the drop; by 0.7 s the buffer read +376. Forward again: **different tail** (up-1a, up-1b) | Back: ¶23, chips "Write on" and "Endings". End: **same text**. "Write on": 1 `stream` (note) with new text. Each rest also fired `spokes` (600 ms) and `variants` (1.2 s) (ours-1a..c) | `restCount` at each 100 ms rest. A drag below it means `stream.truncate(count)` and `isRegenerationHeld=true`. The rest then runs `topUp` → one `note` call from the knob. Floor = max(knob, `lockFloor`, end of the first sentence) so a scrub never sends an empty prefix (that would be a metered Gemini letter). Remove "Write on" as the only path; keep it as a keyboard path (W) |
| 2 Rail shows connections | No gesture: the rail is lit (`focus="tip"`, meters `[1,1,2,1,1,9,9,2]`, up-2). Box hover switches the focus to the box phrase | Nothing in Cover (ours-2) | Port `left-rail.ts` plus `connections.ts`; refresh in one rAF (`main.ts:471`). Source = bge (§4). Hovering a box gives the box focus (`onHover` → `focusPhrase`) |
| 3 Attention boxes | A double click on the knob reveals prefetched boxes (5 in sim) with links to the knob. Each reveal makes the steering stale, so it regenerates (gen 3). Dragging a box hopped "ex" to "ad"; every hop is `onChange`, and 1 regeneration was cancelled and 1 kept (gens 4, 5) (up-3a..c) | Selecting 1 to 3 words gives an emphasis box plus `gist`, `meter`, `select` (sentence rewrite) and `check`. Dragging the box makes a **new selection**; the box does not move (ours-3a, 3b) | Port `attention-knobs.ts` as is. Leads go to `note` as KEY PHRASES. Emphasis boxes stay a separate feature: make them a different gesture (e.g. Alt+select) or retire them, since "select = box" is upstream's |
| 4 Future vectors | Double press, hold 100 + 400 ms: a knob with a preloaded menu of 5. Past the 24 px dead zone a candidate shows; past the 96 px gate it is chosen. Swing ±60° sets the value (5 grades or option sectors); distance 0 to 200 px sets the strength (slight, moderate, strong). Each new value word or strength level regenerates (gens 7, 8, 9). Second and third menus exclude taken axes (up-4-*) | A single press-hold opens the spokes fan (CV lines plus "More: <highlight>"). The gate replaces paragraph text, no knob stays, no strength (ours-4, 5) | Feed `futureknobs` a `DimensionSource`. Restore `secondPressWithin: DOUBLE_PRESS_MS` for vectors (`writer.ts:262`). Spokes: either a single hold that must not fire on the second press of a double, or a chip; test both |
| 5 Realisation scan | After the drops, moving the knob on scored the sentences; all 3 knobs pinned (99%, 87%, 91%) in the right gutter. Each pin is `onChange`: regenerations 10 to 12, 2 cancelled. Status `pin 3`, `steer 0` (up-5) | Missing. The right gutter holds `sp-aside` (CoverAxes, RequirementMap, `SpaceshipWriter.tsx:1304`) | Port `realization-tracker` and `margin-pins`; the source is Cerebras `realize` (§4). The aside yields the gutter while knobs are tracked or pinned |

## 4. Model calls: upstream cadence → our backend
| Call | Upstream trigger and cadence [V] | Upstream backend | Ours today (cover.py modes) | Target |
|---|---|---|---|---|
| Continuation (top-up, regenerate) | `topUp` while the buffer is under 300 words: on each render (`scheduleTopUp`) and at 100 ms rests. `regenerate` at the rest after a discard or a steering change. Retry 1→16 s doubling | Cerebras `gpt-oss-120b`, streamed | `note` + prefix → Cerebras qwen, redacted, `live` priority, Gemini fallback. Empty prefix → Gemini letter. Pre-written stops (`prewrite`) | Same mode, plus `leads` and `controls` fields. Keep `MAX_FAILURES` 2 and never retry a 429 |
| Attention phrases | `attention.prefetch()` after **every dwell** whose word count changed, once the stream has its first chunk (`main.ts:271`). Keyed on the shown text | Cerebras, temperature 0.3 | none | New mode `attend`: Cerebras, text-only prompt (letter so far), ≤200 output tokens |
| Dimension menu | `futureKnobs.preload()` on the same dwells, keyed on (text, leads, taken); a fetch at spawn if stale | Cerebras, temperature 0.3 | none (`spokes` is a menu of material, not axes) | New mode `dims`: Cerebras, text only. Merge with `attend` into one call (§5) |
| Influence (rail) | Tip: 400 ms after the text holds. Box hover: 150 ms. ≤20 sentences | Gemini Decisions `score` (0 to 3 per sentence) | `draws` gives sentence × CV bullets and sentence × requirements (bge, `cover.py:365`), not sentence × sentence | **bge**: cosine of each prior sentence to the focus (the next sentence, or the box phrase), contrast-stretched as upstream. New `POST /cover/{id}/links` (embedder only, unmetered, like `/cover/axes`); cache by key |
| Keyword relevance | 300 ms after the tip or leads hold | Decisions `score` | none | **bge**: the lead's phrase against the tip sentence. Can share the `/links` call |
| Realisation | Per tracked knob, ≤1 request per 300 ms while the text changes (streaming included); only new complete sentences | Decisions `noul` (a probability) | none (`/cover/check` is a claim check, not this) | **Cerebras** `realize`, redacted: one call for **all** tracked controls × new complete sentences. A manner ("somewhat tender") is not a bge similarity |

## 5. Cost table: a 5-minute session with 10 scrubs, 3 boxes and 3 vectors
**Limits** [V]:
- Monthly cap: `FAST_MONTHLY_MICRO_USD`. It is 3,000,000 in `deploy/services.sh:134` (commit b550447, "USD 3/month", **about £2.34** at 0.78). The code default is 1,000,000 and `cover-spend.md` read 1,000,000 live on 12-04; the live value now is **unverified**.
- User share: `FAST_USER_DAILY_SHARE` 0.115 → **26.9p a user a day** at `live` priority.
- Priority: `PRIORITY` (`fast.py:210`) is live 1.0, scrub 0.5, pre 0.5. Speculative calls stop at **13.5p**. The docstring's 85%/60% is stale.
- Rate: 5 calls a second a process (`CEREBRAS_PER_SECOND`).
- The share covers Tailor's chip steers too.

**Unit prices.** Prices are qwen-3.8-27b $0.99/$1.49 per M (`fast.py:47`) at £0.78 per $.
- A rewrite (`note` + prefix, the compact job and CV prompt) costs **at most about 0.20p**. `cover.py:399` says "about 0.26 US cents", but that is at the full prompt, so it is an upper bound; `cover-spend` §7 says $0.00225.
- A cancelled rewrite today is settled at the worst case: about 6.5 kB counted as tokens plus 1400 output, **about 0.65p** [E].
- A small text-only call (attend, dims, realize: about 700 tokens in, 80 out) costs **about 0.06p** (0.055p computed).
- A `spokes` call (`live` priority; compact prompt plus up to 1040 output tokens, `spokes.py:24`) costs **about 0.23p** [E]. A `variants` call (`scrub` priority; up to 640 output tokens) costs **about 0.16p** [E].
- A Gemini claim check (flash-lite, about 3k in, 300 out) costs **about 0.10p**. It comes from the Gemini budget ($5 a month), not Cerebras.

| Item (upstream cadence, counts [E] from the timers plus the run) | Calls | Today's pricing | After the settle fix |
|---|---|---|---|
| Regenerations: 10 scrubs, 1 reveal + 2 hops × 3 boxes, about 3 setting changes × 3 knobs, 3 pins = 29; about 1/3 cancelled (run: 4 of 12) | 19 done + 10 cancelled | 3.8p + 6.5p | 3.8p + 0.8p |
| Attention prefetch (each dwell with a new word count: about 2 rests a scrub plus forward reads) | about 25 | 1.5p | 1.5p |
| Menu preload (the same dwells, plus each change of leads or taken axes) | about 34 | 2.0p | 2.0p |
| Realisation (1 to 3 tracked knobs × about 3 windows of 300 ms per pass, over about 15 passes plus knob moves) | about 120 | 7.2p | 7.2p |
| Influence and relevance | 0 (bge) | 0 | 0 |
| Cover's own: `spokes` (600 ms rest) and `variants` (1.2 s rest), re-fired after each regenerated rest | about 20 + 20 | 7.8p | 7.8p |
| **Cerebras per session** | about 248 | **about 28.8p** | **about 23.1p** |
| Gemini claim checks (one per settled rewrite) | about 10 | 1.0p (Gemini) | 1.0p |

**Fit.**
- **How the priority cap works.** `Gate.stream` reserves `pre` and `scrub` calls against `monthly × user_share × 0.5` on the same per-user usage doc. So they stop once the user's **total** spend for the day reaches 13.5p ($3 cap) or 4.5p ($1 cap), not once speculative spend does.
- **Priorities for the new calls.** `_priority` (`cover.py:675`) would default new modes to `live`. Set `lookahead` = `pre` (a spawn that finds no look-ahead fetches its own at `live`) and `realize` = `live`.
- **Today:** one session (28.8p) is more than a user's whole day (26.9p at $3; 9.0p at $1). `variants` and any `pre` call go dark after about half the session. The month ($3 ≈ 234p) allows about **8 sessions in total**, Tailor included: **it does not fit.**
- **Rate:** realisation for 3 knobs is about 10 calls a second, against a limit of 5. Refused calls are lost scores, and a refused `note` falls back to Gemini.

**Smallest change that fits.** Keep the 100 ms dwell and every regeneration (that is the feel). Then:
0. **`spokes` and endings on demand only.** Fetch spokes when the hold opens the fan, and endings on the chip or V; never on a rest. About 2 uses a session: **0.8p** (−7.0p). The fan already shows "Finding spokes…" while it waits.
1. **Settle cancelled streams on an estimate** (prompt tokens plus streamed characters / 4) instead of the worst case: −5.7p.
2. **Realisation:** make one batched `realize` call when a pass ends, and on a knob rest if a complete sentence is unscored. No requests mid-stream; one call covers all controls. About 20 calls: **1.2p** (−6.0p). The pin appears at most about 1 s later.
3. **Attention + menu:** make one `lookahead` call (phrases + 5 axes). Run it when the **sentence** at the knob changes and the knob has rested 600 ms (key = sentence index, leads, taken), not on every new word count. About 12 calls at 0.08p: **1.0p** (−2.5p). A spawn before it arrives still shows `menuLoading`.

**Result:** about **7.6p a session**. That is about 3.5 sessions a user a day at $3 (1 at $1), about **31 sessions a month** on $3 (10 on $1), and at most 3 calls a second.

## 6. What cannot be identical, and why
- **A finite letter.**
  - The buffer is the rest of the letter: a pass that ends completes it, and top-up stops.
  - Tip influence needs a complete sentence past the knob. At the letter's end there is none, so the rail keeps its last connection.
- **Drag back to word 0 would be an empty prefix,** which is a metered Gemini letter. The discard floor is the first sentence and the lock floor. `rollBack` trims a pass that ends mid-sentence, so a regeneration may end a few words short.
- **Guards can refuse.** Claim checks, `_guard` and `_unslop` can flag, trim or refuse a steered pass. Upstream never refuses.
- **Latency.** Cerebras through Cloud Run is about 0.3 to 0.8 s to the first chunk [E], against upstream's browser-direct call (151 ms in sim). The text after a 100 ms rest appears later.
- **The pin threshold.** 0.8 is calibrated to Decisions' `noul` probability. A Cerebras verdict needs a mapped scale (0 to 1 asked in the prompt, or no/partly/yes). Recalibrate on about 20 hand-labelled letter sentences before trusting "realised".
- **bge "influence" and "relevance" measure similarity, not dependence.** The rail can match upstream's look and timing, not its meaning. The `attend` call stays an LLM self-report, as upstream's is.
- **Dimensions.** Upstream's are a story catalogue. A letter needs its own catalogue: for example tone, warmth, specificity, confidence, pace, with `focus` options filled from the letter (employers, projects). **Owner's choice:** a fixed catalogue picked per context (upstream), or fully generated axes (his description; this costs output tokens and must be guarded against labels that claim skills).
- **Layout.** The right gutter holds the job aside, and the left gutter is about 140 px inside the cover panel. Pins and the rail must share space with the aside, and with the letter header above the text.
- **Keyboard paths** (arrows, V, L, W) are ours, kept for accessibility. Upstream has none.
- **Sim mode.** The mock store needs sim sources for `lookahead`, `links` and `realize`: random, like upstream's `simulated-*`, using fictional data.

## 7. Build list (in order; each item is shippable alone)
1. **Settle aborted fast streams on an estimate** (`fast.py` `settle`), and **move spokes and endings to on-demand** (§5 step 0).
   - *Accept:* a stream closed after 3 chunks settles less than 25% of the worst case; a completed one settles its usage as today.
   - *Test:* pytest. A Gate with a fake LLM that yields 3 chunks; close the generator; assert the `store.settle` amount.
2. **Gesture 1 parity in `writer.ts`.** `restCount`, `discardIfBehindRest`, `isRegenerationHeld`; the rest at `DWELL_MS` 100 tops up; floor as in §3.
   - *Accept (Playwright, mock):* drag back past the rest shows +0 in the status. After a 100 ms rest there is exactly 1 `/cover/stream` `note`. Forward shows a different tail. Dragging to the start sends no empty prefix.
   - *Test:* vitest on `createWriter` with a fake `TextSource`. Count `complete` calls per rest, not per word; check that `truncate` is called below `restCount`.
3. **`leads` and `controls` in the steer prompt.** `Steering` and `DimensionContext` gain `leads`. `note` accepts `leads[]` and `controls[]` and renders upstream's KEY PHRASES and CONTROLS blocks after the job and CV bytes (prompt cache). Strength is snapped to slight, moderate or strong.
   - *Accept:* the prompt contains both blocks only when they are non-empty; the fact rules are unchanged.
   - *Test:* pytest on `Note.prompt()`, plus a golden-string test of `controlLine`.
4. **Attention boxes plus the `lookahead` mode.** Port `attention.ts`, `attention-knobs.ts` and `boxFromLine` into `lib/spaceship`. A double click on the knob expands and collapses (`main.ts:209`). Selecting text makes a box. The mock gets a sim source.
   - *Accept:* boxes are shaded in 5 levels and linked to the knob; dragging hops the keyword; a double click deletes. One `lookahead` per sentence-at-knob rest of 600 ms or more. No React render during a drag (React Profiler: 0 commits).
   - *Test:* vitest for `boxFromLine`, `coverageOf` and `runsAtLeast`, plus a Playwright box drag.
5. **Rail, connections and relevance on bge.** Add `POST /cover/{id}/links` and port `left-rail`, `connections` and `keyword-relevance` with their delays and caches.
   - *Accept:* the rail lights without a gesture once a sentence follows the knob; hovering a box switches the focus within 150 ms plus the round trip. At 6x CPU, during a scrub: p95 frame ≤16.7 ms and 0 long tasks over 50 ms from the rail (`qa/lag-trace.mjs` pattern).
   - *Test:* pytest for `/links` (cosines in order, no model call); vitest for `withContrast` and `litOf`.
6. **Vectors: `DimensionSource` from `lookahead`, plus the double press-hold.** Knobs stay and steer; `preload` uses the cached look-ahead; spokes are re-homed per §3.
   - *Accept:* the gesture-4 steps of `/private/tmp/claude-501/-Users-eshansharif-dev-projects-proximity-sensor/01d1f548-abd3-45b1-879b-530d023a4fde/scratchpad/parity/up.mjs` (a scratchpad file: copy it into `web/qa/` before it is cleared) pass on ours. 3 knobs show distinct axes. Each change of value word or strength level gives one regeneration at rest.
   - *Test:* Playwright replays `up.mjs` steps 4 and 5 against mock.
7. **Realisation and pins.** Add the `realize` mode (batched, Cerebras, no Gemini fallback), port `realization-tracker` and `margin-pins`, and add the box and pin zones to the status line.
   - *Accept:* a pin needs a score of 0.8 or more after recalibration. A pin moves to its sentence in the right gutter, and the aside yields. Moving back before the sentence removes the pin. At most 1 `realize` call per pass end.
   - *Test:* vitest on the tracker with a fake source (batching, cache key); pytest on `realize` redaction (no email or phone reaches the fake LLM).
8. **Cost guard check.**
   - *Accept:* rerun §5 with the mock counting calls by mode; in one scripted session the summed `micro_usd` of the Cerebras calls is at most 100,000 (about 8p), and the peak is at most 3 calls a second.
   - *Test:* a Playwright script that tallies requests by `mode`.
