# Cover v6 live gate (e2e account, 2026-12-05)

Fictional e2e account only; password from Secret Manager (never printed). Scripts in the main checkout under
.tsf/review/cover-v6/live/ (v6.js api|ui, axes-time.js, fps-v6.js, spend.sh). Logs record paths, statuses, timings
and counts, never letter or CV text.

## Axes (3a58965 live)
- 200 on 3 jobs. First call per job built the axes: 52.3 s (cold embedder), 9.1 s, 9.8 s.
- Cached after that (axes-time.js, 2 rounds x 3 jobs): measure 0.47 to 0.68 s, outline 0.21 to 0.28 s.
- Line 10 (4afc99d) builds the axes during the first draft and keeps them across new gap answers. Not live yet;
  first-open time after it not measured.

## Spokes via api (3a58965, fictional letter)
- 3 calls, 200, 4 spokes each, 0 dropped, best set; round trip 1.5 to 1.6 s (server 0.9 to 1.1 s).
- Cost from tailor logs: 1,148 / 1,257 / 1,391 micro-USD.

## UI gate (30406b9 live since 02:11Z)
- Letter view by default: Letter tab selected, no cards on the surface.
- First UI run on 3a58965 failed: both writer spokes calls refused "nothing new to bring in" (fixed in line 9).
- First run on 30406b9: no spokes call; the harness moved the knob while the saved letter was still playing in, so
  the knob went back to the end. Harness waits longer now; not a product fault (checked by logging the trigger's
  conditions in the test browser only).
- Passing run 02:38Z: fan ready 3.8 s after the knob rested (one spokes call, 4 spokes); hold opened the fan;
  sweep previewed 12 spokes from the cache: press-to-text p50 9.4 ms, p95 16.6 ms, max 16.6 ms (pointer event to
  text change, in the page). Release kept the spoke. Drag over two words drew a box; a click stepped it to medium.
- Video: .tsf/review/cover-v6/live/ui/page@22efe0bca91bb88cc25b5e284aabe799.webm (main checkout); shots u1 to u6.

## Spend per knob rest
- Spokes (measured, tailor log): 1,795 micro-USD on the UI rest (2 kept, 2 dropped by the dead band); 1,148 to
  1,391 on the api rests. Mean of 4: 1,398 micro-USD.
- Endings (estimated, not measured: the log gives bytes only): about 1,450 micro-USD per call, from the spokes call's
  measured micro-USD per byte (1,795 / 8,190 bytes) times the endings' 6,250 to 6,380 in + 180 to 490 out bytes.
- Fault found: one UI session sent 10 endings calls (each spoke preview changed the sentence at the knob and the
  100 ms dwell asked again). Line 11 asks only after a 1.2 s rest and never while the fan is open: one per rest.
- Per knob rest after line 11: one spokes call plus at most one endings call, about 2,850 micro-USD (spokes measured
  mean 1,398 + endings estimate 1,450), about 0.23p at 0.79 GBP per USD.

## Frames (prod build, sample, CPU 6x): see fps-v6.txt. Fan sweep p95 16.8 ms, box drag p95 16.8 ms.

## First open of a never-drafted job (cb8c685 live, 02:56Z)
- Job 5135d2 (no letter, no axes from earlier probes). Write note clicked at t=0 (Letter view: the draft starts).
- First words of the draft: 8.1 s.
- Axes: asked at 7.0 s, answered at 52.1 s (44.7 s). One build only (the request waited for it; api log shows a single
  /axes call): tailor log "cover axes built ms=45224 themes=10", on an embedder that was scaled to zero.
- Plan tab cards: 4 ms after the tab click (axes already there). Draft fully written at 191 s (letter streamed with
  claim checks; one continuation pass).
- Sweep: 1 endings call from the hold on (line 11 works), 1 spokes call (4 spokes, 1,908 micro-USD).
- Unexplained: the spokes call built the axes again at 02:59:51 (7,489 ms, warm embedder), same job and instance as
  the 02:57:21 build. Line 12 logs the reason for any build.
- Gate "dials in 2 s on first open": FAIL on a cold embedder (52 s). The build is 7.5 s on a warm embedder. Line 12
  warms the embedder when the Cover tab opens, which helps only when the tab opens before the draft; in the Letter
  view they start together. Remaining options: keep one embedder instance warm, or a lighter build (fewer label
  windows). Not done.

Cover v6 live gate: PASS on cached axes, press-to-text, fan, boxes, endings and frames; FAIL on first-open axes time with a cold embedder (52 s).
