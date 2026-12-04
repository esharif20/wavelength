DEGRADED: single-context (the caller ruled out sub-agents, so the design review and the detector/browser evidence ran in one context)

# final-5: UI/UX re-review after the final-4 N1-N10 and F15 fixes

This review is read-only. No source was edited.

The tree is main at `a058dc5`.

## Evidence

**How the app was run**
- Vite dev server on :5247, `web/mock.html?as=owner#/jobs`, real Chrome (headless) through playwright-core. The server was stopped afterwards, and the other ports (:5173, :5199, :5200, :5203) were left alone.
- The scripts are `r5.mjs`, `r5i.mjs` and `r5h.mjs` in the session scratchpad. The raw numbers are in `final-5/run-static.json` and `final-5/run-interactions.json`.

**Shots saved to `final-5/` (60 files)**
- At 1024, 1512, 1920 and 2560:
  - Jobs at 0.8 s, 3 s and 6 s after load.
  - Cover at 0.8 s, 3 s and 13 s after opening (13 s is after autoplay has finished).
  - The Export and Own model menus.
  - Search, Queue and Profile.
- In dark at 1512: Jobs and Cover.
- Interaction shots (`x-*`): dial drag outward (mid-drag, at release, and 3 s later) and inward to -0.44 (`x-dial-neg-*`), hover over the writer at 6x CPU throttle, hold at 650 ms, 2 s and while sliding, V mid-letter and at the end, Focus, and the Jobs preview after the writer has been opened once.

**Shots I opened**
- Jobs: 1512 (cold and 3 s), 2560 at 6 s, dark 1512.
- Cover at 13 s: 1512, 1920, 2560.
- Profile 1512, Search 1024, Queue 1512.
- Jobs 1024, Cover 1024 at 13 s, and the Export and Own model menus at 1512.
- Interactions: `x-dial-dragging`, `x-dial-released`, `x-dial-neg-released`, `x-cover-hold-2s`.

The other shots were measured through the DOM only (rects, scrollHeight, text). I make no visual claims about them.

**Console:** no page errors anywhere. Two 404s and two `net::ERR_FAILED` remain on load. They are the same as in final-4, and I did not trace them.

**Detector:** `impeccable detect` on `web/src` gives the same two warnings as final-4, at new line numbers:
- `index.css:1141`: `.skill-ask`, a 3 px left accent border.
- `index.css:605`: `.boxpop`, a 3 px top border on a rounded element.

### Measured interactions

| Interaction | Result |
|---|---|
| Pointer over the writer, 6x CPU throttle (CDP) | The throttle was checked: a fixed busy loop took 26 ms at 1x and 153 ms at 6x. On the finished letter: 120 moves over 6.1 s. **0 page errors.** Long-animation-frame entries over 50 ms: 0 (the API is supported, and the observer was registered before the moves). rAF gaps: p50 17 ms, p95 17 ms, max 33 ms, with none over 50 ms. During autoplay (1.2 s after opening, 80 moves): 0 errors and 0 long frames. Limits: this is headless Chrome, and a CPU throttle does not slow the GPU or the compositor, so real-device numbers may be worse. |
| Hold on the knob (mid-letter) | Works. At 650 ms the panel shows "asking for endings…". At 2 s it shows "as is · 1 2 3 4", the current sentence, and "move sideways to pick, release to take". Sliding sideways shows the diffed ending, and sliding back and releasing keeps the text. |
| Hold or V at the letter's end (where autoplay leaves the knob) | **Nothing happens.** There is no panel and no message. Pressing Esc afterwards closes the whole writer (see R1). |
| V (mid-letter) | Works. The panel says "← → to pick, Enter to take, Esc to keep", and Esc keeps the text and stays in the writer. |
| Focus | `sp sp-focus` fills the 1512x982 viewport, and Esc leaves it. |
| Dial drag (Startup, outward to +0.50) | The rows re-rank live. In the one mid-drag frame (150 ms after motion stopped) no text overlaps. "← BIG COMPANY" stays visible. Ferrous Labs stays selected. "+ ADD A JOB" stays whole. "Undo drag" appears. After release: "5/8 picked today", dock You 5, and a packet burst runs router → matcher → you. But Today/Ingest also drops from 14 to 13 (R4). |
| Dial drag (Startup, inward to -0.44: final-4's failing direction) | Brindle Cloud takes rank 1, and **Ferrous Labs stays selected**: the centre and Why still show it. "7/8 picked today" = You 7, and Today stays 14. |
| Export / Own model menus (1512) | Export opens Copy / Download .txt / Download .tex. Own model opens Copy for Claude / Copy for ChatGPT / Set your prompt / Tone spider, a Paste letter box, and Check claims / Copy formatted (disabled until something is pasted). Both work, but Own model shows 7 controls at once. |
| CoverPreview after the writer has been opened once | It plays the saved opening word by word ("I am applying for the ML Platform Engineer role at Ferrous Labs. In my last role I built a…"). |

### The first screen

- At 0.8 s, Live already reads 14 / 14 / 14 / 8 / **6**, which matches "6/8 picked today", with the hop times. This holds at all four sizes and in dark.
- At 1512 and above, CoverPreview sits in the Why panel. At 1024 the Why panel is a collapsed "WHY" edge tab, so the preview is off-screen until it is opened. On a cold load it shows only "Subject: … / Dear Hiring Manager," and a knob. This is static by design: with no saved letter, it makes no model call.

## 1. Score: 29 / 40 (was 27)

| # | Heuristic | final-4 | final-5 | Δ | Why |
|---|---|---|---|---|---|
| 1 | Visibility of system status | 3 | **3** | 0 | Better: the dock is correct from 0.8 s, agrees with the list, and sends a visible burst on release. Held back by two gaps: hold and V give no feedback at the letter's end (R1), and an outward drag drops Today/Ingest (R4). |
| 2 | Match with the real world | 2 | **2** | 0 | The tray still reads `»21w/s ▼54ms ¶76+0 steer 0 ◷14/16`. Also "Interests ×2", "Above bar", and an Ingest count that changes when you steer. |
| 3 | User control and freedom | 3 | **3** | 0 | Undo drag, selection kept, Esc in Focus, Esc in the scrubber keeps the text. Esc after a silent V closes the writer. |
| 4 | Consistency and standards | 3 | **3** | 0 | One writer head (Own model · Export · **Focus**) at every size. The Profile tag "RESEARCH VS PR" is clipped. |
| 5 | Error prevention | 3 | **3** | 0 | Unchanged: Confirm/Dismiss and "Choose one" on mail (`queue-1512`). |
| 6 | Recognition rather than recall | 3 | **3** | 0 | Hold and V are found by a wordless pulse only, and they do nothing at the place the pulse appears (the end). |
| 7 | Flexibility and efficiency | 3 | **3** | 0 | V, arrows, End, hold-scrub, Focus, an Export menu. |
| 8 | Aesthetic and minimalist design | 2 | **3** | +1 | The header is clean (an avatar menu, no tagline), the Why chips are 3 words, and the writer chrome has one primary action. The voids remain: the Why middle (~335 px at 1512, ~790 px at 2560), ~160 px between the letter body and the sign-off, and ~520 px of hatching under the cover card at 2560. |
| 9 | Error recovery | 2 | **3** | +1 | No pointer errors (N1). Profile shows a "NO PDF" chip with "Try again". |
| 10 | Help and documentation | 3 | **3** | 0 | Unchanged. |

Sum: 3+2+3+3+3+3+3+3+3+3 = **29**.

## 2. N1-N10 (and F15)

- **N1** (writer throws on hover): **Fixed.** 0 errors in 120 moves at 6x throttle.
- **N2** (blank first 3.5 s, then a 262 px jump): **Fixed.** The frame is at y 182 and the body at y 466 from 0.8 s through 13 s at every size.
- **N3** (empty cover canvas at 1920 and 2560): **Partly.** The facts now sit beside the letter at 1920 and 2560 (a 1280 px card). But the letter page is still a fixed 880 x 300 box. That leaves ~160 px between the body and "Kind regards", and ~520 px of hatching below the card at 2560.
- **N4** (writer sold through a button only): **Partly.** At 1512 and up, CoverPreview is mounted and plays once a letter is saved. On a cold load it is a static subject line and greeting. At 1024 it is hidden in the collapsed Why tab.
- **N5** (sentence chips, empty Why middle): **Partly.** The chips are short ("+ STRONG CV FIT"). The middle of the panel is still empty below the preview.
- **N6** (dock starts at zero, no sign of steering): **Fixed.** You 6 = 6/8 at 0.8 s. A release gives a packet burst and You 5 = 5/8.
- **N7** (side effects of a drag): **Fixed.** On a -0.44 drag, Brindle takes rank 1 and Ferrous stays selected. "+ ADD A JOB" is whole. No overlap in the one mid-drag frame checked.
- **N8** (Profile error clipped, page scrolls): **Fixed.** A "NO PDF" chip with "Try again", and scrollHeight equals the viewport at all four sizes on every view.
- **N9** (header text): **Fixed.** An avatar menu, with no tagline at 2560.
- **N10** (writer chrome): **Partly.** The head is now Own model · Export (Copy / .txt / .tex) · Focus as primary, and a one-time knob pulse was added. The tray jargon is unchanged, and the pulse names nothing.
- **F15** (Profile bullets): **Fixed.** Each bullet carries a vector-derived dial tag, with a per-dial count strip above. Residue: the "RESEARCH VS PR" tag is clipped.

## 3. Regressions

None found in what I checked:
- Jobs, Cover and the interactions at 1512.
- Jobs and Cover at 1024, where the spider and "Add a dial" are whole.
- Cover at 1920 and 2560.
- Profile, Queue and Search at the sizes I opened.

Two of the findings below are older than the final-4 fixes:
- R1: the end-of-letter guard `if (!ending.trim()) return` dates from `df185b4`.
- R4: final-4 already saw "Today 10 beside Ingest 11". `LiveDock.tsx` has changed since `15816fc` (+49/-16).

At 1024 the Cover sign-off and facts sit below the fold inside the stage's own scroll, as the 880 px card did before.

## 4. Remaining findings (max 6)

**R1. Hold and V do nothing at the letter's end, which is where autoplay leaves the knob and where the nudge pulses.**
- File: `web/src/lib/spaceship/writer.ts`. In `openScrub`, `if (!ending.trim()) return` (~line 755).
- Fix: when the knob is at the end, scrub the last sentence. At minimum, show "move back into a sentence" in `.sp-scrub`, so a press never silently does nothing. That press also leaves Esc to close the whole writer.

**R2. The Why panel middle is still empty, and the preview is static on a cold load.**
- Files: `web/src/components/jobs/WhyJob.tsx` and `web/src/components/cover/CoverPreview.tsx`.
- Fix: let the preview flex into the free height, with more words and a larger type. When nothing is saved, play the frame lines (address, date, subject, greeting) word by word, so the first screen shows writing without a model call.

**R3. The cover page is a fixed 300 px box.**
- Files: `web/src/components/cover/SpaceshipWriter.tsx` and `sizePage` in `web/src/lib/spaceship/writer.ts`.
- Problem: there is ~160 px of blank between the body and the sign-off at every size, and ~520 px of hatching below the card at 2560.
- Fix: size the page to the laid-out lines, so the sign-off follows the body. Above ~2000 px, scale the letter's column and type with the canvas.

**R4. A dial drag changes the dock's Today/Ingest from 14 to 13 (and every hop count).**
- File: `web/src/components/jobs/LiveDock.tsx` (and the blip source in `InboxView.tsx` ~line 308).
- Problem: ingest is upstream of steering, so its count should not move. Only Above bar, Matcher and You should change. Otherwise "routing by meaning" reads as "jobs vanished".
- Seen only on the outward drag: the inward drag kept Today at 14. The cause is unverified, and it may be a mock artifact. `LiveDock.tsx:235` reads `data.current.blips`.
- Fix: build the dock's ingest, embedder and router counts from the unfiltered day.

**R5. The writer tray is still in code.**
- Files: `web/src/lib/spaceship/statusline.ts` and the tray in `SpaceshipWriter.tsx`.
- Problem: the tray reads `»21w/s ▼54ms ¶76+0 steer 0 ◷14/16`.
- Fix: keep at most two readable items ("76 words", "14 of 16 calls left today"), and move the rest to a title or Focus mode. In the same pass, change the knob's pulse to show the gesture names once ("hold · V endings").

**R6. Small clipping.**
- Problem: the Profile dial tag "RESEARCH VS PR" is cut off (`profile-1512`). The writer's "62 words" HUD sits on top of the letter's glyphs beside the knob while holding (`x-cover-hold-2s`).
- Files: `web/src/components/jobs/ProfileView.tsx` (the tag column) and `web/src/lib/spaceship/futurehud.ts` / `.sp-hud`.
- Fix: give the tag column min-content width, or use the short axis label. Offset the HUD above the line box, or give it a panel background.

Questions skipped: this is a read-only report for the calling agent, so there is no user to question in this run.
