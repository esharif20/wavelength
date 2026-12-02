# Signal: UI reference research

Date: 2026-12-02. Method: design-taste-frontend SKILL.md read in full and applied (page vs app-screen split, house rules,
"idea from the subject", "one live thing"). The skill's scripts (draw.mjs, inspect.mjs) were NOT run; this is research only.
Tags: [observed] = seen in rendered screenshot, computed style, CSS or bundle. [inferred] = reasoned from those.

Tools used per fetch:
- curl: both HTML shells, both JS/CSS bundles, the font files list (no page content beyond the shell; both are client-rendered).
- Playwright (Node) driving installed Google Chrome, headless, 1440x900: rendered screenshots, computed styles, clicks
  (lessons flyout, lesson 2, Play, Sequence view), a 390px resize. Screenshots were viewed with the Read tool.
- grep over downloaded bundles for library signatures (counts, not full reading).
- Firecrawl skills exist locally but were not needed. Only generic requests were made; no personal data sent.

## 1. TL;DR

1. Both references are single-screen "workbenches", not scrolling pages: one fixed viewport, panels around a central animated stage.
2. Teaching loop is the same: pick a lesson, watch a staged animation, poke a part of it, read the decoded detail beside it.
3. Learn Arduino = warm paper (#f6eddd), navy ink, teal accent, real 3D scene (three.js) with callout cards on dashed leader lines.
4. Protocol Explorer = white/navy "blueprint" in one mono face, isometric SVG scene, always-visible packet table, light/dark theme.
5. Progressive disclosure is by tabs and steps (Overview/Pinout/Example/Specs; five numbered steps per protocol), never a wall of text.
6. Neither uses a UI framework or animation library: vanilla JS/TS, CSS keyframes with one expo-out easing, rAF, localStorage. Cheap to match.
7. Signal should keep the workbench grammar and the trace table, but own a cool-grey ground, vermilion "match" accent, and one grotesque face.
8. Signature demo: drag the radar, watch one real event travel the real services with measured per-hop milliseconds, and see the feed change.

## 2. Learn Arduino (https://learn-arduino-red.vercel.app/)

Rendering: HTML shell of 22 KB with a full loader and a noscript lesson list [observed]. App boots from a 7 KB entry
that lazy-loads a ~870 KB `main` chunk and 21 locale files [observed]. The loader covers the page until the 3D board is built and
every lesson thumbnail is rendered ("Drawing the lessons 2/16") [observed].

Layout and grid [observed, 1440x900]
- One "artboard" with CSS grid regions: left icon sidebar (collapsible, ~62px, expands to labels), brand header top-left,
  progress card + live date/clock top-right, 3D stage centre-left, right column (info card above code card, ~400px),
  bottom lesson carousel with thumbnail cards. A faint circuit-trace SVG runs behind everything as background texture.
- Stage overlays: callout cards with leader lines to parts, floating view toolbar (rotate, zoom, reset, flow, schematic),
  minimap, tooltips, part inspector dialog, schematic overlay.
Navigation model [observed]: sidebar (Home, Lessons, Components, Simulator, Settings, Language); lessons are a bottom carousel
and a flyout of 16 items; keyboard WASD pan, Q/E rotate, +/- zoom, R reset, F current flow, C schematic.
Typography [observed from computed styles]
- Asap (variable, wdth axis) body 16px/400, colour #4f535b. Asap Semi Condensed for chrome: brand h1 36.5px/600, tracking 4.7px, uppercase;
  tab labels 17.5px/700 uppercase +0.7px; panel titles 18px/700 uppercase. JetBrains Mono for the code card and inline code only.
- So: condensed uppercase labels, humanist sans body, mono only where real code is.
Palette [observed, CSS variables]
- bg #f6eddd, bg-deep #efe3d1, sidebar #e9dcca, card #f9f2e5, line #cec0ad, navy ink #18213d (and #24304a), body ink #4f535b,
  muted #696d74, faint #ada293, teal #1aa3a1 (deep #3f7f8e), trace #d3bea3. Syntax: keyword #2a56a3, function #c0652d.
  Extra: amber #f0a53a, red LED #e5533d. Dominant: cream ground, navy text, one teal accent, hues come from the 3D parts themselves.
Interactivity [observed]
- Lesson 2 "Blink an LED": the 3D board is wired, callouts name GND / PIN 13 / LED / resistor, the info card says "Click the resistor to try
  other values; click the LED to change colour and timing". Code card has Run, Copy, Expand; a Serial Monitor and live "param" controls
  appear while running; parts glow and current flow can be toggled. The code is real and the simulation runs it [inferred: a sketch interpreter].
- Manipulate (click part, edit value, edit code) then observe (LED blinks, serial output). Progress 0/16 persists [inferred, localStorage x9].
Animation [observed CSS]: 0.34s cubic-bezier(.2,.8,.2,1) panel entrances, 0.7s "celebrate", 0.9s param-flash, 0.5s linear current-flow dashes,
0.6-0.9s pulse; loader progress bar. Respect for reduced motion present (`animation:none!important`).
Components: sidebar, brand lockup, progress card, tabbed info card, code editor card with run, serial console, callout cards, view toolbar,
minimap, tooltip, inspector, schematic overlay, lesson carousel cards, 22-language switcher, settings.
Educational structure [observed]: 16 lessons in one "Basics" track (board, LED, button, knob, colours, light, sensor, sound, piano, motor, heat,
servo, wheel, plant, force, final project). Each lesson = Overview / Pinout / Example / Specifications tabs. Components library as a second entry.
Tech stack [observed/inferred]: Vite build (hashed /assets), vanilla JS modules, three.js (WebGLRenderer, InstancedMesh, MeshStandardMaterial,
PCF soft shadows; version ~r10x chunk), small Web Audio use, localStorage, no React/GSAP/Framer signatures found. Hosted on Vercel.
Weak spots to avoid: uppercase tracked labels everywhere (skill bans them), several 11-13px labels, the page is desktop-first (not checked at phone).

## 3. Protocol Explorer (https://protocol-explorer-alpha.vercel.app/)

Rendering: 7 KB shell with `<div id="app">`, strict CSP, theme set before paint from localStorage/prefers-color-scheme [observed].
Single 506 KB JS bundle plus 72 KB CSS; no framework signatures (no React, three, WebGL); 31 inline `<svg` templates, `createElementNS`,
canvas x7, rAF x9, ResizeObserver x6, localStorage x13, 20 Web Animations `animate(` calls [observed]. Looks like vanilla TypeScript.
Layout and grid [observed, 1440x900]
- Top bar (logo, OSI layer 1-7 selector, Search "Cmd K", layout toggles, fullscreen, keyboard help, language, light/dark).
- Three columns via CSS grid with variable tracks (`--list-w`, `--details-w`, 11px gaps) plus a bottom dock: left protocol list (~290px),
  centre scene (Network / Sequence tabs), right details (~260px), bottom "Packet flow" table spanning centre+right.
- Panels are 1px bordered boxes with square corners and corner crop marks on the logo; dense, instrument-like.
Navigation model [observed]: list filtered by tabs All 39 / Core 11 / Application 19 / Security 9; the selected protocol expands into its
5 numbered steps inline; Cmd-K search; OSI layer chips highlight which layer you are in; keyboard shortcuts sheet; panel collapse buttons.
Typography [observed]: Noto Sans Mono everywhere (body 16px/400, h1 27px/800 +2.3px tracking, h2 20px/800, h3 29px/800, table 12-13px).
Palette [observed, CSS variables]: ground #fdfdfe, panel #fefeff, ink #0032a0 (strong #00238a), soft #5a73a8, muted #7d96c6, line #6f94c9 / #c8d6ec / #e3e9f3,
active #1f5fe0; semantic: DNS blue #0a78f5, TCP green #00a86b, Request amber #f8b900, Response violet #7656e0. Dark: ground #0b1020, panel #0f1628,
green becomes #00ef98. Every colour is a token (hundreds of `--k-*` tokens generated per theme), so dark mode is a remap.
Interactivity [observed]: Play/Pause, Step, Back, Reset, speed (1x). Pressing Play steps the lesson: a labelled isometric scene
(Client, Router, DNS resolver, Web server, Internet cloud) shows the packet moving; each step ticks green in the left list; the right panel swaps
to "Step N of 5" with detail rows; the bottom table row highlights in sync; end state "Lesson complete" with round-trips, total time, page size.
Sequence view re-draws the same packets as a ladder diagram with timestamps (0.012s...). Manipulate = step/scrub/switch view; observe = table, diagram, bytes
("every packet decoded byte by byte" per its description) [bytes view not opened].
Animation [observed CSS]: one easing `--ease-out: cubic-bezier(.16,1,.3,1)`; 0.2-0.5s dialog/menu/dot-pop; `lane-flow .55s linear infinite` for moving
dashes; caret blink `steps(1)`; reduced-motion respected. Motion is functional, never ambient.
Components: protocol list with expandable steps, segmented controls, OSI chips, command palette, theme/language toggles, packet table, ladder diagram,
isometric device illustrations, status pill (ACTIVE), key-value spec list, fullscreen.
Educational structure [observed]: 39 protocols grouped Core / Application / Security, each with Overview (what, layer, port, transport, RFCs),
5 steps, packet table, sequence view, completion summary. Layers 1-7 give a mental map.
Weak spots to avoid: all-mono at 12-13px is tiring; the stage leaves large empty areas at rest; table row detail is small.

## 4. Shared design DNA (worth borrowing)

1. One screen, fixed regions, no page scroll: stage in the middle, explanation right, evidence (code / packet table) in a dock. [observed in both]
2. Stage-first teaching: the picture is the lesson; text is a caption that changes per step. Click a part, get a labelled card.
3. Staged lessons with a visible progress spine (numbered steps ticking green, 0/16 progress).
4. Evidence synchronised with animation: highlighted row, ladder diagram, serial output all follow the same clock.
5. Tabs for depth (Overview / Pinout / Example / Spec; Network / Sequence) so beginners see one layer and experts open more.
6. Real artefacts, not illustrations of them: real sketch code, real packet fields and byte sizes, real RFC names.
7. Tokenised palette with semantic colours per concept (DNS blue, TCP green) and a remap for dark mode.
8. One easing curve, short durations (0.2-0.5s), looping linear dashes for "flow", everything respects reduced motion.
9. Keyboard-first: Cmd-K, WASD/QE, step/play shortcuts, tooltips naming shortcuts.
10. Calm craft: square or near-square corners, no shadows on resting panels, no glass, no gradients (matches the skill's app rules).
11. Cheap stack: vanilla + Vite, hand-built SVG/canvas, localStorage progress, i18n from day one.

## 5. Proposed identity for Signal (distinct from both)

Idea sentence (skill step 4): on Signal, the event's journey, measured in real milliseconds at every hop, becomes the page's only
decoration. Competitor test: another pub/sub explainer would not have a per-hop clock as its visual material. The two references are
paper-warm and blueprint-blue; Signal is cool grey-green graphite with one hot "match" colour, so it reads as a live instrument.

Palette (light default, dark is a token remap; no gradients, glows, violet/indigo, or cream+terracotta)
| Role | Light | Dark |
|---|---|---|
| Ground | #E9ECE7 | #0F1412 |
| Panel (tone step, no hairlines) | #F4F6F2 | #171D1A |
| Sunken (feed, table) | #DDE1DB | #0B0F0D |
| Ink | #101714 | #E8ECE6 |
| Ink soft (secondary only) | #4A5650 | #9AA69F |
| Match accent (vermilion) | #E8431F | #FF5C38 |
| Near-miss / below threshold | #8A948E | #5C6761 |
| Latency scale (single hue, 4 steps) | #BFD8D2 #6FB3A6 #2E8B7A #145A4E | #1F3B36 #2F6B5F #4FA392 #8ED6C3 |
| Warning / killed worker | #C98A00 | #E6A91A |
| Fault (error, lost recall) | #B3261E | #FF7A70 |
Rules: vermilion appears only for "this matched / this is your subscription"; the teal ramp only for time; grey for everything else.
Concept axes on the radar use position and labels, not a rainbow.

Type pairing: Schibsted Grotesk (variable; display 700 tight tracking, text 400) as the one reading face, sentence case, no tracked uppercase.
Geist Mono (or JetBrains Mono) only for real payloads: gRPC frames, JSON events, trace IDs, with tabular figures in numeric tables.
Scale (five steps): 14 / 16 / 20 / 32 / 72-96 (landing only). Numbers in the lab are 32px tabular figures, labels 14px.

Motion principles
1. Motion is data: a particle moves only because a real trace span says so; its duration equals the measured duration (scaled by one visible factor, e.g. 1x/0.1x).
2. One easing (cubic-bezier(.16,1,.3,1)) for UI; linear for flow along links; no bounces, no ambient loops.
3. Transform and opacity only; at rest nothing moves; every motion has a reduced-motion version (static trace with timestamps).
4. Entrance stagger 60-90ms for panels; control feedback within 100ms; changes in the feed use FLIP reorders so matches visibly rise and fall.
5. Failure is shown by stillness: a killed worker stops pulsing and its lane greys out; latency injected lengthens the actual hop.

Layout skeletons (desktop 1440; phone gets its own stacked composition). Equal 24px outer margins, 12-col grid, 12px gaps, tone steps not borders.
- Landing / story (a page, scrolls): left 7 cols headline "Steer a subscription. Watch it match." + one sentence + one button "Open the radar"; right 5 cols a live
  mini-radar already running against real events. Then chapters as full-width fields that change ground colour: (1) what an embedding is,
  (2) the router, (3) the workers, (4) what breaks. Each chapter has one manipulable figure, not a card grid.
- Steer: stage = radar (65% width, square, dominant), right column = chosen concepts with weights and threshold slider, bottom dock = the 5 nearest
  recent events as rows with similarity score. Drag a spoke, the dock re-sorts live.
- Feed + why this matched: left 7 cols feed (rows rise/fall, similarity bar, timestamp), right 5 cols explanation card for selected event:
  per-axis contribution bars (cosine terms), which partition and worker matched it, and the threshold line crossed. Tabs: Why / Route / Raw.
- Network inspector: stage = pipeline (publisher > queue > embedder > router > N workers > delivery) laid left to right as nodes with real queue depth badges;
  bottom dock = trace table (span, service, start, duration, bytes) synced to the animation; right = selected span details (gRPC method, status, payload).
  Scrubber and speed 0.1x/1x; "pin event" button follows one event ID.
- Experiment lab: left controls (rate, workers, threshold, partitions queried, injected latency, kill worker; each with the current value and a Run button),
  centre three stacked time-series (throughput, p50/p95/p99 latency, recall) in uPlot, right "Run history" with A/B overlay and the delta between runs.
  Header strip states the run's finding in one sentence generated from the numbers.

## 6. Signature interaction (30-second demo) and alternatives

Signature: "Drag, then follow one event home."
0-8s Radar: user drags the subscription toward "security incidents"; the feed re-sorts live (backend: real cosine similarities from the router).
8-20s Cut to inspector with that exact event pinned: it travels publisher > queue > embedder > router > 3 worker lanes > delivery, each hop labelled with
its measured span duration (backend: trace spans with start/end timestamps; queue wait; embedder latency; gRPC fan-out per worker).
20-30s Kill one worker mid-flight; its lane greys, the event re-routes or is missed, and a recall counter ticks from 100% to the measured value
(backend: worker health, retry/timeout results, recall vs exact brute-force ground truth computed offline over the same event set).
Shows: similarity scores, per-hop latency, recall under failure. Nothing is canned; the video is a screen recording of live backend data.

Alternative A: "Turn the threshold knob." Single slider, feed on the left, precision/recall dot-plot on the right; each tick re-queries the real index.
Measures: match count, recall and precision against ground truth at that threshold, and matching-worker latency change (higher threshold prunes work).
Alternative B: "Query fewer partitions." Lab screen: slide partitions queried from 8 to 2 while the event rate is held; throughput climbs and recall falls on the
same chart with a shaded run history. Measures: sustained events/s, p95 end-to-end latency, recall per run; the trade-off curve is the payoff.
(Optional C if a third is wanted: "Inject 200ms latency in one worker" and watch p99 spike while p50 stays flat, measured per hop from spans.)

## 7. Recommended frontend stack

- Vite + React 19 + TypeScript SPA (no SSR needed; the app is a live client). Reason: matches the references' Vite/client-rendered model, fastest solo iteration.
  Use plain React over Next.js; ship a static story page with prerendered HTML only if SEO matters (Vite SSG plugin or a tiny Astro landing).
- Styling: CSS variables for the tokens above plus Tailwind v4 for layout speed; Radix UI primitives (slider, tabs, dialog, tooltip) for accessible controls.
- State: Zustand for the live store (selected event, run state) and TanStack Query for run history/experiment results.
- Live data: WebSocket or SSE from a thin gateway that streams trace spans (OpenTelemetry-shaped JSON) and feed events; keep one typed event schema shared with the backend (protobuf or zod).
- Radar and inspector: hand-built SVG with d3-scale/d3-shape (not the whole d3), both references prove this is enough. Animate with the Web Animations API or
  Motion (Framer Motion's small package) for FLIP list reorders. Use Canvas 2D only if particles exceed ~500. No three.js; there is no 3D to teach.
- Charts: uPlot for the three live time-series (tiny, fast, streaming); visx or plain SVG for the recall-vs-threshold scatter.
- Kill the "fake": keep a tiny `traceReplay` module so the same span log can be replayed for the demo video and for tests.
- Persistence: localStorage for chapter progress and theme (as both references do); URL hash for experiment settings so runs are shareable.
- Quality: Playwright for screenshots at 1440/768/390, axe for accessibility, reduced-motion snapshot; run the taste skill inspector on the production build.
- i18n: skip at first; keep strings in one file so it can be added (both references ship 22 languages, which is not a v1 need).

Open risks: backend must emit per-hop timestamps and an exact-match ground truth for recall; without them the inspector and lab become decoration.
