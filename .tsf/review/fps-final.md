# FPS check (production build, vite preview :5244, sample mode, 6x CPU throttle, 1512x982)

60 pointer steps (50 ms apart, plus Playwright overhead so each drag ran ~4 s), rAF intervals in ms. PASS if p95 <= 17.5.

| Interaction | p50 | p95 | max | frames >33 ms | model calls | Result |
|---|---|---|---|---|---|---|
| Steer: radar spoke handle | 16.7 | 16.8 | 33.4 | 4 | 0 | PASS |
| Cover note: axis PullBar | 16.7 | 33.3 | 33.4 | 18 | 0 | FAIL |
| Tailor CV: Me <-> Job | 16.7 | 16.7 | 33.4 | 1 | 0 | PASS |

Notes
- ">33 ms" counts the 33.3-33.4 ms frames, i.e. single dropped frames at 60 Hz. Nothing went past 33.4 ms.
- Cover PullBar: 18 of 312 frames (about 6%) dropped one frame, enough to push p95 to 33.3.
- Model route requests (/cover, /tailor) during every drag: 0.
- Single run each, no repeats, so the Cover result is not tested for noise.
- Script: scratchpad fps.js (not in repo). No source edited.

## Re-run after the PullBar fix (8cb10ba), prod build, 6x CPU, same machine
| Interaction | p50 | p95 | max | frames >33 ms | model calls | Result |
|---|---|---|---|---|---|---|
| Steer: radar spoke | 16.7 | 16.8 | 16.8 | 0 | 0 | PASS |
| Cover note: axis PullBar | 16.7 | 16.7 | 16.8 | 0 | 0 | PASS |
| Tailor CV: Me↔Job | 16.7 | 16.7 | 33.2 | 1 | 0 | PASS |
Three runs; the Cover PullBar gave p95 16.7-16.8 each time (was 33.3).
