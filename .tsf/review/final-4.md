DEGRADED: single-context (the caller ruled out sub-agents, so the design review and the detector/browser evidence ran in one context)

# final-4: UI/UX re-review after the F1-F15 fixes

This review is read-only. No source was edited.

The tree is main at `15816fc` (clean apart from untracked `.tsf/`).

## Evidence

**How the app was run**
- Vite dev server on :5241, `web/mock.html?as=owner`, real Chrome (headless) through playwright-core. The server was stopped afterwards. :5173 was left alone.
- There was no `wl-seen` pre-seed, and no tour appeared (F4 holds).
- The scripts are `review4.mjs` and `probe.mjs` in the session scratchpad. The raw metrics are in `final-4/run.json`.

**Shots saved to `final-4/`**
- At all four sizes (1024x768, 1512x982, 1920x1080, 2560x1440):
  - `jobs-*`: Jobs 3 s after load (the dark shot is at 2.5 s).
  - `jobs-cold-0.8s-*`: Jobs at 0.8 s.
  - `cover-0.8s-*`, `cover-*` and `cover-6s-*`: Cover at 0.8 s, 3 s and 6 s after clicking Cover note.
  - `search-*`, `queue-*` and `profile-*`.
- `jobs-dark-1512`.
- Interaction shots at 1512:
  - `x-dial-dragging` and `x-dial-released`: a drag of the Startup dial from 0 to -0.5.
  - `x-cover-V`: V pressed on the knob.
  - `x-cover-hold`: knob dragged back 120 px, then held.
  - `x-cover-future`: click, then hold on the knob.
  - `x-cover-focus`: Focus mode.

**Shots I opened**
- Jobs: 1024, 1512, 2560, dark 1512, and cold 0.8 s at 1512.
- Cover: 1024, 1512 (3 s and 6 s), 1920 and 2560.
- Search: 1024 and 1512.
- Queue and Profile: 1512 only.
- All interaction shots.

**Shots captured but not opened:**
- Jobs 1920.
- `jobs-cold-0.8s` at 1024, 1920 and 2560.
- `cover-0.8s` at every size.
- `cover-6s` at 1024, 1920 and 2560.
- Search 1920 and 2560.
- Queue and Profile at 1024, 1920 and 2560.

I make no visual claims about these. The only measurement used from them is Profile's document height at 1024.

**Console:** besides N1, the console logged a 404 on Jobs, Search and Profile, and two `net::ERR_FAILED` on Profile. I did not trace them.

**Interactions exercised**

| Interaction | Result |
|---|---|
| Dial drag | Works. Rows re-rank live during the drag, the moved rows flash, and "Undo drag" appears. In the mid-drag frame the Data Engineer row's ASSESSMENT chip overlaps the Kestrel Compute title while rows move, and the dial's "← BIG … COMPANY" label is half hidden under the dot. |
| Cover autoplay | Works at about 7 words/s, and the whole 76-word letter has played by about 11 s. |
| V | Works. A popover shows "as is / 1-4" with the alternative ending. |
| Double-click and hold | Works. The future-knob fan (warmth / technical / length) opens. |
| Focus | Works. Full-screen dark, and Esc leaves it. |
| Hold for endings | **Not verified.** My hold followed a 120 px drag-back, which triggered a rewrite (the paragraph count went from 43+33 to 41+8), not the endings popover. This is not a bug claim. |

**Frame rate** (rAF count, headless and unthrottled, so it is optimistic):
- Jobs idle: 60.1 to 60.5 fps at all four sizes, with no frame over 34 ms.
- During a dial drag at 1512: 60.4 fps.
- Cover autoplay at every size: 60.1 to 60.5 fps.
- Focus: 60.7 fps.
- The cover numbers had no pointer on the page. See N1: with a pointer over the writer, every frame throws.

**Deterministic scan:** `impeccable detect` on `web/src/components` is clean. On `web/src` it found two warnings:
- `index.css:1098`: a 3 px left accent border on `.skill-ask` (side-tab).
- `index.css:602`: a 3 px top border on a rounded element.
Both are minor and not related to the three features. No overlay was injected.

**Skills applied**
- impeccable `critique`: Nielsen 0-4 scoring, cognitive load, dead space.
- From design-taste-frontend, only the rules that fit an Operate surface: no blank stretch over about half a screen, no section huddled on one side, and fill voids with the main thing at a larger scale.
- Its landing-page bans (tiny tracked caps, monospace, hairlines) clash with the incumbent identity the owner chose, so they were not scored. The brief wins.

## 1. Score: 27 / 40 (Acceptable; was 25)

| # | Heuristic | final-3 | final-4 | Why (shot) |
|---|---|---|---|---|
| 1 | Visibility of system status | 2 | **3** | The dock has per-hop ms (281/61/13/52), and once the replay settles You 6 = "6/8 picked today" (`jobs-1512`). It still counts up from 0 for about 3 s (`jobs-cold-0.8s-1512`: You 0). |
| 2 | Match with the real world | 2 | **2** | "bar", "stretch", "Interests x2", "steer 0", "¶20+42", "◷ —", "embedder" are all still there. |
| 3 | User control and freedom | 3 | **3** | Undo drag, Esc in Focus and the menu, Close X. |
| 4 | Consistency and standards | 2 | **3** | There is one dial readout form, one cover path (writer plus an Own model menu), and the same writer head at every size. |
| 5 | Error prevention | 3 | **3** | Mail Confirm/Dismiss, and "Choose one" before Confirm on an ambiguous mail (`queue-1512`). |
| 6 | Recognition rather than recall | 2 | **3** | Grab cursor, the dot grows, a ghost drag on load, and the writer plays by itself. The knob's hold, double-click-hold and V are still only in an aria-label. |
| 7 | Flexibility and efficiency | 3 | **3** | V, arrow keys, End, Focus, queue arrows. |
| 8 | Aesthetic and minimalist design | 2 | **2** | The dock, queue and handoff are cleaner. Large voids remain: the Why panel middle (about 450 px at 1512, about 900 px at 2560), the cover canvas at 1920 and 2560, and the gap between the letter body and the sign-off. |
| 9 | Error recovery | 3 | **2** | The Profile error is now clipped mid-word ("NO PDF: THE SAMPLE CV HAS NO P"), and the writer throws an uncaught ReferenceError every frame while hovered (N1). |
| 10 | Help and documentation | 3 | **3** | The tour runs on demand only, and "?" sits beside the queue, mail and Today. |

Sum: 3+2+3+3+3+3+3+2+2+3 = **27**.

### The three features on the first screen

1. **Spaceship writing: one click, not zero.**
   - Cover note now opens straight into a self-playing draft. Focus, the future knobs and V all work.
   - The Jobs screen itself still shows no live writing.
   - For the first 3.5 s the writer shows two lines on a blank 300 px page. Then the letter header lands and shoves the text down 262 px (N2).
2. **Semantic routing steered by the spider: reads as a control now.**
   - The ghost drag, grab cursor, rank flash and Undo drag land.
   - The Live dock does not react to a drag, so the link between "steer" and "route" is told by the list, not by the system (N6).
3. **Distributed system visible: yes.**
   - The pipeline row with per-hop ms, the stats column, and the radar tab are visible at every size I opened.
   - It still starts from zero on load.

## 2. F1-F15 status

| Finding | Status | Notes |
|---|---|---|
| F1 Writer not on first screen, blank page | **Partly** | Fixed: it opens straight into the writer, autoplays at about 7 w/s, and the hint is gone. Not fixed: no live writing on the Jobs screen, and the first 3.5 s are near-blank and then jump (N2, N4). |
| F2 Dock contradicts list | **Partly** | Fixed: after the replay, You = picked, and hop ms persist. Not fixed: You starts at 0 for about 3 s (1024 at 3 s: 5; dark 1512 at 3 s: 2), and after a drag Today 10 sits beside Ingest 11 (N6). |
| F3 Spider clipped at 1024/1280 | **Fixed** | Whole spider and Add a dial at 1024x768. 1280 not re-shot. |
| F4 Forced tour | **Fixed** | |
| F5 Handoff dominates cover | **Fixed** | One "Own model" menu. |
| F6 HUD illegible | **Partly** | Fixed: 28 px knob hit area, and colour-coded numbers. Not fixed: the tray `.sp-status` is 11 px at 64% alpha ink. That matches the commit ("tray 11 px"), but final-3 asked for 12 px in full ink-2. The `.sp-hud` near the knob was not measured. |
| F7 Cover canvas wastes space | **Partly** | Fixed: the page is centred. Not fixed: at 1920/2560 the 880 px card fills about 40% and 35% of the canvas, with hatching around it (N3). About 215 px sat between the body and "Kind regards" at 1512 with 41 of 76 words shown; the finished letter was not shot. |
| F8 Dock dead space | **Fixed** | About 40 px of slack above the row at 1512. Acceptable. |
| F9 Spider not steerable-looking | **Fixed** | Side effects in N7. |
| F10 Why sentence-heavy, empty bottom | **Partly** | Fixed: collapsible rows. Not fixed: the "chips" are 6-7 word uppercase sentences, and the first wraps out of its tint at 1512. The middle half of the panel is empty (N5). |
| F11 Queue text-heavy | **Fixed** | Closing-soon chips and "?" help. Residue: the mail quotes still show on the Assessment cards. |
| F12 Search clips and cramps at 1024 | **Fixed** | Query bar on top at 1024, and the snippet is gone. Residue: the sort segment's "PAY" cell still floats in an oversized slot. |
| F13 Header cluttered | **Partly** | Fixed: the sound sentence is gone. Not fixed: "dev-user@dev.local · allowlisted · 15816fc" is still inline at 1512+, and at 2560 a new 13-word tagline appears (N9). |
| F14 Chip soup on cards | **Fixed** | 3-4 chips, details on the selected card. "reached you in 3.7 s" shows at 2560 only. |
| F15 Profile static text dump | **Not fixed** | The bullets are still plain text with no axis tags. The tab-bar error is now uppercase and clipped mid-word. The page scrolls (N8). |

## 3. New or remaining findings, ranked by impact

**N1. The writer throws on every frame the pointer is over it (COVER).**
- Screen: Cover at every size. Measured at 1512: 0 errors before hover, 20 `ReferenceError: Cannot access 'underAt' before initialization` after 20 pointer moves.
- File: `web/src/lib/spaceship/pointer.ts:162-163`. `let underAt` and `let underEl` are declared after the factory's `return {…}`, so they are never initialised. `tick()` throws at line 185 as soon as the hand is on the page.
- Effect: the rest of `tick` (zone, steering rate, pull) cannot run on hover. I did not verify the visible effect.
- Origin: `df185b4`, which predates final-3. The same order (`return {` at line 149, `let underAt` at 162) is already there, so it is not a regression from these fixes.
- Fix: move both `let`s above the `return`, with the other state. Add a test that dispatches a pointermove over `.sp-page` and asserts there is no error.

**N2. The first 3.5 s of the cover are near-blank, then the letter jumps 262 px (COVER).**
- Screen: Cover at every size; `cover-1512` at 3 s against `cover-6s-1512`.
- File: `SpaceshipWriter.tsx:211` and `:257`. `frameOf` (the header and salutation) arrives with the stream's `letter` event at about 3.5 s. Until then the body sits at top 182, then moves to 444 while autoplay is reading.
- This is the identity moment, and it shows two lines on an empty card, then a layout shift. The timing is from the mock.
- Fix: render the frame at open from what the client already has (the profile's name and contact, today's date, the company, the role), or reserve its height. The body should start where it will stay.

**N3. The cover canvas is still mostly empty at 1920 and 2560 (COVER, plus the panel in `jobs/CoverNote.tsx`, LAYOUT).**
- Screen: Cover at 1920 and 2560 (`cover-2560`: an 880 px card in a 2100 px column, with about 750 px of hatching below).
- Files: `SpaceshipWriter.tsx` and `lib/spaceship/writer.ts` (the page size), and the panel in `jobs/CoverNote.tsx`.
- Fix: let the page grow with the column, for example clamp 880 to 1200 px with type scaling to match. Put the FocusRail and the company facts in the side gutters instead of below.

**N4. The Jobs first screen still sells the writer through a button only (LAYOUT for the slot, COVER for a compact writer mode).**
- Screen: Jobs at every size.
- Files: `IdleStage.tsx` / the Why panel (`WhyJob.tsx`).
- Fix: put a 3 to 4 line live preview of the selected job's draft, playing, in the Why panel's empty middle (see N5). Clicking it opens the full writer.
- This also solves the Why dead space.

**N5. Why "chips" are sentences and half the panel is empty (LAYOUT).**
- Screen: Jobs at 1512 (YOUR CV FITS THE REQUIREMENTS STRONGLY wraps out of its tint) and at 2560 (about 900 px empty between THE MATHS and KEPT).
- File: `WhyJob.tsx`.
- Fix: chip labels of 3 words or fewer ("CV fit", "Near aim"), with the sentence in a title or behind "?". Fill the middle with N4, or with the mini spider that cover mode already shows there.

**N6. The Live dock starts from zero and shows no sign of steering (LAYOUT).**
- Screen: Jobs.
  - At 1512, 0.8 s after load: You 0 beside "6/8 picked today".
  - Mid-drag, and 250 ms after release: Today 10 beside Ingest 11, and node counts unchanged. Only those two frames were checked.
- File: `LiveDock.tsx`.
- Fix: seed the node counts at their settled values and animate packets on top, instead of counting up. When a drag ends, send one burst router → matcher → you, so you can watch routing by meaning react to the dial.

**N7. Side effects of a dial drag (LAYOUT).**
- Screen: Jobs at 1512 (`x-dial-released`).
- File: `InboxView.tsx:406`. The inline "Re-ranking…" status pushes "+ ADD A JOB" out of the Today header, so it is clipped to "+ ADD A".
- Also, the default selection follows rank 1, so the centre and Why switch from Ferrous Labs to Brindle Cloud. An explicitly clicked job was not tested.
- Rows overlap while they move during the drag (`x-dial-dragging`).
- Fix: show re-ranking as a dot that takes no width, and clip or fade rows while they move so text never overlaps.

**N8. Profile's error and scroll (LAYOUT).**
- Screen: Profile at 1512, in the sample-CV "No PDF" state. The error chip is clipped mid-word: "NO PDF: THE SAMPLE CV HAS NO P".
- The document is taller than the viewport at 1024 (scrollHeight 1057 against 768) and at 1512 (1023 against 982), so the page can scroll.
- File: `ProfileView.tsx`.
- Fix: a "No PDF" status chip with "Try again", and the sentence in a title. Bound the side columns to the viewport so only the panels scroll, not the page.

**N9. Header text (LAYOUT).**
- Screen: Jobs at 2560 shows "Jobs matched to your CV. See why each one fits, then tailor and apply." beside the logo. At 1512 and up, "dev-user@dev.local · allowlisted · 15816fc" is still inline.
- File: the app header (`stream/index.tsx`).
- Fix: drop the tagline, or make it 3 words or fewer. Fold the account, allowlist and build hash into one account menu.

**N10. Writer chrome: five equal actions, with the gestures hidden (COVER).**
- Screen: Cover at every size. The head row is OWN MODEL, FOCUS, COPY, DOWNLOAD .TXT, DOWNLOAD .TEX, all the same ghost weight.
- The tray reads "¶20+42", "steer 0", "◷ —".
- Hold, double-click-hold and V still live only in the knob's aria-label.
- File: `SpaceshipWriter.tsx` (head and tray).
- Fix: merge Copy, .txt and .tex into one "Export" menu, with Focus as the one primary action. When autoplay ends, show a one-time chip next to the knob ("V endings · hold fan").

Questions skipped: this is a read-only report for the calling agent, so there is no user to question in this run.
