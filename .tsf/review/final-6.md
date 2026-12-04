DEGRADED: single-context (the caller ruled out sub-agents, so the design review and the browser evidence ran in one context)

# final-6: UI/UX re-review after the final-5 R1-R6 fixes

Read-only. No source edited. Tree: main at `213133c` (15 commits since final-5's `a058dc5`).

## 0. Regressions (new since final-5)

1. **The dock's three figures now count different things.** At load it reads Today **10** · Good fits **6** · Removed **6**, so 6 + 6 = 12 > 10. After an outward drag it reads 10 · 5 · 6.
   - The cause is the R4 fix. `LiveDock.tsx:236` counts `arrived` from `b.today` blips only. `above` and `removed` (`:237-238`) still count every blip, including picks delivered on earlier days.
   - Today dropping from 14 (final-5) to 10 on a cold load is the new definition, not lost jobs. But the stats column no longer adds up.
2. **Profile CV rows: the text column now starts at a different x in each section.** Experience text starts at x≈538 and Projects at x≈612 (`profile-1512`).
   - The cause is the R6 fix: `.cv-rows` is a per-`<ul>` grid, so each section sizes its tag column to its own widest tag ("RESEARCH VS PRODUCT" sits only in Projects).
3. **The content below the letter moves as the stream grows** (mild, and a by-design follow-on of R3). At 1512, between the 3 s and 13 s samples:
   - the sign-off moves 654 → 676 px;
   - the facts block moves 750 → 828 px.

   The page now grows a line at a time (`writer.ts:544`) instead of reserving 300 px. This is measured at two samples only, not as a continuous CLS trace.

Not regressions, but worth knowing:
- The sender block (name and contact) is still blank at 3 s and filled by 13 s. It was identical in final-5's `cover-1512.png`, and its space is reserved, so nothing shifts.
- The 1024 run logged three 404s against two elsewhere (untraced).
- Two `net::ERR_FAILED` remain, as in final-5.

## Evidence

- **Server and browser:** Vite on :5251 (`web/`), `mock.html?as=owner#/jobs`, headless Chrome through playwright-core. The server was stopped afterwards. :5173, :5199, :5200 and :5203 were left alone.
- **Scripts:** `r6.mjs` (static), `r6i.mjs` (interactions), `r6t.mjs` (clean throttle rerun) and `r6q.mjs` (preview probe), all in the session scratchpad.
- **Raw data:** `final-6/run-static.json` and `final-6/run-interactions.json`.
- **Shots** (`final-6/`), at 1024, 1512 and 2560:
  - `jobs-cold` (0.8 s) and `jobs-3.5s`;
  - `cover-3s` and `cover-13s`;
  - `cover-ownmodel`;
  - `search` and `profile`;
  - plus `jobs-dark-1512` and the interaction shots (`x-dial-out-*`, `x-dial-in-*`, `x-end-hold-*`, `x-end-V*`, `x-esc-knob`, `x-cover-hover-6x`).
- **Shots I opened:**
  - jobs-3.5s at 1512, 1024 and 2560;
  - jobs-cold-1024 and jobs-dark-1512;
  - cover-13s-2560, cover-3s-1024 and the top of cover-3s-1512;
  - cover-ownmodel-1512;
  - profile-1512 and search-1024;
  - x-dial-out-released, x-end-hold-slide, and a crop of x-end-hold-2s.

  Everything else was measured through the DOM only. I make no visual claims about those shots.
- **Not checked:**
  - the Own model menu's second step (Prompt and tone, Paste its letter);
  - the knob's pulse wording;
  - undo after taking an ending;
  - the 1024 Why drawer opened (its preview copy was empty while off-screen, which is a limit of this run, not a bug);
  - the inward-drag shot (DOM only).
- **Detector:** `impeccable detect web/src` (regex only) gives the same two warnings as before:
  - `index.css:1154`, a side-tab 3 px left border;
  - `index.css:605`, a 3 px top border on a rounded element.

### Measured interactions (1512x982)

| Interaction | Result |
|---|---|
| Dial drag outward (Startup → +0.50) | Today **10** during the drag (4 samples), at release and 3 s later. Pipeline: Ingest/Embedder/Router 10/10/10, Matcher 8→7, You 6→5 (shot). "5/8 picked today", Ferrous stays selected (shot), Undo drag shown. 0 errors. |
| Dial drag inward (→ -0.50) | Today **10** throughout (DOM). Good fits 6→7, "7/8 picked today". Ingest is drawn on the canvas, and I did not open this shot. Selection not measured (the probe hit the nav). |
| Hold at the letter's end (where autoplay leaves the knob) | **Works.** 650 ms: "asking for endings…". 2 s: "as is · 1 2 3 4", the last sentence, "move sideways to pick, release to take". The slide shows a diff, and sliding back and releasing keeps the text (verified). |
| V at the end (End, then V) | **Works.** "← → to pick, Enter to take, Esc to keep". Esc hides the scrubber, keeps the text, and leaves focus on the knob. |
| Esc from the knob (nothing open) | The writer stays open, twice. Esc is now ignored on `.sp-main`/`.sp-layer` by design (`InboxView.tsx:287`). The X closes the writer. There is no visible response to the key. |
| Pointer over the writer, 6x CPU | A clean rerun (`r6t`, not saved to disk). During autoplay: 100 moves, 0 errors, 0 long animation frames, rAF p50/p95/max 17/17/33 ms. On the finished letter: 0 errors, 0 long frames, 17/17/17 ms. The single 159 ms long frame and 133 ms gap in `run-interactions.json` are my own 6x calibration loop (151 ms), which ran after the observer was registered. Headless only; the GPU is not throttled. |

### Static facts

- **Own model menu:** 4 controls (Copy for Claude · Copy for ChatGPT · Prompt and tone · Paste its letter, plus "?"), down from 7.
- **Writer status row:** "76 words · 14 of 16 left today · ?", then "+warmth +technical +length ♪ on".
- **Cover page:** at 13 s it is 202 px tall at 1024/1512 and 237 px at 2560 (was a fixed 300). The sign-off sits ~30 px under the body.
- **At 2560:** the page is 1120 px wide, with 16 px text (13 px at 1512). The card ends at y 902 of 1440.
- **Why preview at 1512 and 2560:** on a cold load it types "4 December 2026 / Hiring Manager / Ferrous Labs / London / Subject / Dear Hiring Manager," by about 3.5 s.
- **Why preview at 1024:** a second copy is mounted in the stage (`.stage-cover`, 237x126). Its text box is 80 of 200 px, so only the date and "Hiring Manager / Ferrous Labs" show.
- **Pages:** scrollHeight equals the viewport on Jobs, Search and Profile at every size. No Profile tag is clipped (8 of 8).

## 1. Score: 30 / 40 (was 29)

| # | Heuristic | final-5 | final-6 | Δ | Why |
|---|---|---|---|---|---|
| 1 | Visibility of system status | 3 | **3** | 0 | Both final-5 gaps are closed: hold and V answer at the letter's end, and Today/Ingest hold through a drag in both directions. But the new 10/6/6 mix of scopes replaces "14→13" as the dock's mismatch. The sender block is blank for more than 3 s. |
| 2 | Match with the real world | 2 | **3** | +1 | The tray now reads "76 words · 14 of 16 left today". The labels "Good fits" and "Interests doubled" are plain. Residue: "¶1 76/60–90" in the facts, "+warmth +technical +length ♪ on", and Search's "1 ≥ 0.69 · 6 filtered". |
| 3 | User control and freedom | 3 | **3** | 0 | Esc no longer throws away the writer from the knob, Esc in the scrubber keeps the text, and Undo drag works. A rubric 4 would need every path confirmed, and undo after taking an ending was not tested. |
| 4 | Consistency and standards | 3 | **3** | 0 | Same writer head at every size. The CV rows now align differently per section (Regression 2). |
| 5 | Error prevention | 3 | **3** | 0 | Unchanged. |
| 6 | Recognition rather than recall | 3 | **3** | 0 | The gestures now work where the nudge points, but they are still found by a pulse, and I did not verify its wording. |
| 7 | Flexibility and efficiency | 3 | **3** | 0 | Unchanged: V, arrows, End, hold-scrub, Focus, Export. |
| 8 | Aesthetic and minimalist design | 3 | **3** | 0 | Gains: Own model shows 4 controls, the sign-off follows the body, and the letter scales at 2560. Remaining voids at 2560: the Why preview is an 890 px bordered box with ~640 px empty, there is ~540 px of hatching under the cover card, and the Why panel has a ~430 px gap in cover mode. At 1024 the stage preview is cramped. |
| 9 | Error recovery | 3 | **3** | 0 | 0 page errors in every run. |
| 10 | Help and documentation | 3 | **3** | 0 | Unchanged. |

Sum: 3+3+3+3+3+3+3+3+3+3 = **30**.

## 2. R1-R6

- **R1 (hold/V silent at the letter's end): Fixed.** Both open the scrubber on the last sentence, and Esc keeps the text and stays in the writer.
  - Sample-data caveat, kept out of the score: the four mock endings (`lib/jobstore.ts:713`) are lowercase fragments. At the end they replace the whole last sentence with "served features to models over gRPC at low latency."
- **R2 (empty Why middle, static cold preview): Partly.** The preview now takes the free height and types the frame with no model call. At 1512 it reads well. At 2560 it is a mostly empty 890 px box. At 1024 a stage copy now exists but is clipped to three lines.
- **R3 (fixed 300 px page, 2560 void): Partly.** The sign-off gap is gone (~30 px) and the letter scales at 2560. The ~540 px of hatching below the card at 2560 is unchanged, and the page now grows as it streams (Regression 3).
- **R4 (drag drops Today/Ingest): Fixed.** Today, Ingest, Embedder and Router stay at 10 in both directions, and only Matcher and You move. The fix introduced Regression 1.
- **R5 (tray in code): Fixed** for the tray (two readable items and a "?"). Residue: the style chips, and "¶1 76/60–90" in the facts. The pulse wording was not checked.
- **R6 (clipping): Partly.**
  - Profile tags: not clipped, but this caused Regression 2.
  - The word-count HUD: now a chip with a background, 4 px higher. While holding at the end, "76 words" still covers "stores" on the line above (`x-end-hold-2s`).

## 3. Remaining findings (max 5)

**F1. The dock's stats mix today-only and all-time counts (10 / 6 / 6).**
- File: `web/src/components/jobs/LiveDock.tsx:236-240`.
- Fix: count `above` and `removed` over `all.filter(b => b.today)`, the same scope as Today. Alternatively, give Good fits its own scope label, so that Today ≥ Good fits + Removed always holds.

**F2. The Why cover preview: a void at wide sizes and cramped at 1024.**
- Files: `web/src/components/cover/CoverPreview.tsx`, `web/src/index.css` (`.why-preview`, `.cover-preview-text`, `.stage-cover`).
- Fix: cap the box at its content height plus a few lines, and let the Why panel's spare height go to evidence or to nothing rather than a bordered empty card. At 1024, give `.stage-cover` room for the subject and greeting, or show only those two lines.

**F3. Wide-screen cover canvas.**
- Problem: ~540 px of hatching below the card at 2560, and ~430 px of blank in the Why panel between The Maths and Kept.
- Files: `web/src/components/cover/SpaceshipWriter.tsx` and the `.cover-note .sp` rules in `web/src/index.css`.
- Fix: centre the card vertically in the stage, or carry the facts column down to fill the card height. Scale the line height along with the type above ~2000 px.

**F4. The CV row tag column differs per section.**
- Files: `web/src/components/jobs/ProfileView.tsx:525` (`.cv-rows`) and `web/src/index.css`.
- Fix: one shared tag-column width across sections, either a fixed `ch` width from the widest tag in the profile or a single grid wrapping all sections with subgrid. Or use the short axis label ("RESEARCH") so all tags fit one narrow column.

**F5. The knob's word-count chip covers the line above.**
- File: `web/src/lib/spaceship/pointer.ts:262`.
- Problem: while holding at the end, "76 words" sits over "stores" in the line above.
- Fix: place the chip to the right of the knob on its own line (`first.right + 6`, same top), or above only when that line's text ends left of the chip.

Questions skipped: this is a read-only report for the calling agent, so there is no user to ask in this run.
