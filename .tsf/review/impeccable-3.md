⚠️ DEGRADED: single-context (lane rule "never start review subagents"; Assessment A and B ran in one context. B's detector came back clean before A's notes were written, so it had little to anchor.)

# Impeccable critique + audit 3: Profile left column, Why column, Jobs "Why it fits"

Data: `mock.html?heavy=1` (26 bullets, 41 skills, three own dials, long titles). Theme: dark. Viewports: 1512x982 and 2560x1440.
Shots: `.tsf/review/impeccable-3/` (`before-*` = lane/polish at e774d19, `after-*` = this commit; `cmp-whycol-1512.png` side by side).

## Assessment B: detector and browser evidence

| Check | Profile 1512 | Jobs/Why it fits 1512 | Profile 2560 | Jobs/Why it fits 2560 |
|---|---|---|---|---|
| `impeccable detect --json` (ProfileView, WhyJob, InboxView, Connections, Eligibility, IdleStage, SearchView, Help, FitMap) | 0 findings, exit 0 | | | |
| Live overlay (`detect.js` injected, `[Human]` tab) | No anti-patterns | No anti-patterns | No anti-patterns | No anti-patterns |
| axe-core, WCAG 2.0/2.1/2.2 A+AA, every fold opened | 0 violations | 0 violations | 0 violations | 0 violations |

Live server stopped with `live-server stop --keep-inject` (no project files touched). No false positives to dismiss.

## Critique: Nielsen heuristics (Operate surface)

| # | Heuristic | Score | Key issue |
|---|---|---|---|
| 1 | Visibility of system status | 3 | Pending ring and "Let go to save." are good; "checking..." under Connections can sit for a while with no time cue |
| 2 | Match system / real world | 3 | "bar", "fit 0.6" and raw 0.35 scores still leak engineer language into Why it fits |
| 3 | User control and freedom | 3 | Undo drag, folds, Use automatic; Skip has no undo in the Why column |
| 4 | Consistency and standards | 3 | Why column now uses one fold pattern; Posting is a button styled like Skip but opens a link |
| 5 | Error prevention | 3 | Delete my data is red and isolated at the foot |
| 6 | Recognition over recall | 3 | Fold summaries ("0.83 against a bar of 0.69", "junior · 41 skills") show the hidden content's gist |
| 7 | Flexibility and efficiency | 2 | No keyboard shortcuts for Keep/Skip on the Jobs screen |
| 8 | Aesthetic and minimalist design | 3 | Left and Why columns are calm now; the middle pane at 2560 is two-thirds empty |
| 9 | Error recovery | 3 | "Not saved: ..." messages say what failed |
| 10 | Help and documentation | 3 | One line per section plus `?` popovers; the tour is on demand |
| **Total** | | **29/40** | **Good** |

Design specificity: authored. The radar, dials, match words and the "can you apply" block belong to this product; the blueprint-grid stage and uppercase condensed labels are consistent across all three screens.

Cognitive load: the Why column was the worst offender (7 stacked blocks with uneven gaps and a stray link). It is now 5 blocks on one 20 px rhythm, with reasons, evidence and maths behind two matching ruled folds. Profile's left column shows 4 decisions at most (Open your inbox, two folds, Connections).

## Audit health

| # | Dimension | Score | Key finding |
|---|---|---|---|
| 1 | Accessibility | 4 | axe 0 violations on all four pages; folds are buttons with aria-expanded; sliders have valuetext |
| 2 | Performance | 3 | No layout animation on the screens reviewed; ghost/nudge animations are one-shot and off under reduced motion |
| 3 | Theming | 4 | Dark paper fixed earlier; the one inline `boxShadow` colour in WhyJob was removed for a token class |
| 4 | Responsive | 3 | Works at both sizes; at 2560 the Why-it-fits middle pane leaves ~60% empty (owner: lane mail) |
| 5 | Implementation integrity | 4 | Detector clean; one spacing scale (`--s*`) in the Why column |
| **Total** | | **18/20** | **Excellent** |

## Fixed in this pass (my files)

- Why column rhythm (`WhyJob.tsx`, `index.css` `.why-flow`): one 20 px gap between blocks, 8 px inside; the match word and its two reasons are one block; "Show the maths" link became a fold, "The maths: 0.83 against a bar of 0.69", stacked with "More reasons and evidence" as one ruled list; the interest highlight uses `bg-match-tint text-match-text` instead of an inline colour.
- Stretch dial end labels (`Dial.tsx`): "My CV as it is" squeezed to two lines against a long target role at both sizes; the short end now keeps one line and the long end wraps flush right.

## Remaining P0/P1

No P0.

- **[P1] Why it fits leaves most of the middle pane empty at 2560** (requirement rows cap at ~700 px, the gap/skills cards end at y≈630 of 1080). Owner: lane mail, `web/src/components/jobs/FitMap.tsx` (requirement map). Suggested: `/impeccable layout`.
- **[P1] Why it fits still speaks in raw numbers** ("fit 0.6 or more", "0.35" per gap). Owner: lane mail, `FitMap.tsx`. Suggested: `/impeccable clarify`.

## P2 (not fixed, noted)

- Posting wraps to its own line under Kept / Mark applied / Skip in the 360 px Why column, and is a link styled as a button. `WhyJob.tsx` (mine): could become a `linkbtn` beside the heading.
- No keyboard shortcuts for Keep/Skip. `InboxView.tsx`.
- "checking..." under Connections has no time limit or retry text. `Connections.tsx`.

Tests: `make test-web` green (276).
