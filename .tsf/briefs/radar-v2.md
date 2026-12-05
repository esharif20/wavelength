# Radar v2: dials that add, never knock out (owner, 2026-12-05 ~04:45Z)
Owner: "I'd have something on ML and AI, change something unrelated like Frontend, and a role associated with ML/AI disappears. There are common errors like that, not just that one. Diagnose it, fix it, and research ways to make this way more intelligent, flexible, accurate and robust."

Diagnosis and research: .tsf/research/radar-steer.md (read it all; it has file:line references).

Root cause: all three stages are zero-sum.
1. **Dials are "X versus Y" directions folded into one normalised vector.** Frontend vs Infra is −0.596, and Frontend vs ML −0.126.
2. **The bar is recalculated from the steered vector on every weights save** (core.go:277, profile.go:180).
3. **The top-8 cut has no stickiness**, and jobs under the bar are hidden outright (jobs.go:500-549, live.ts:52-62).

## Build (the research's recommended fix)
1. **Score.**
   - `score = cos(e, b) + κ·Σ w_i·max(0, s_i)`, with `s_i = (e·d_i − μ_i)/σ_i` centred and scaled on the archive, and κ ≈ 0.05, tuned by the eval.
   - No normalisation. A negative dial penalises only jobs on its own concept side.
   - Own dials go on the same scale.
   - Store μ and σ per dial (nightly, or in build_vectors).
   - Keep Go (steer.go) and TS (rescore.ts) matching within 1e-6.
2. **Bar from the CV match alone**, recalculated nightly or when the CV changes, never on a weights save.
   - Above the bar = clears it, OR is within δ and strongly matches a raised dial.
   - Jobs under the bar are shown as "below your bar", never silently dropped.
3. **Picks.**
   - ONE shared selector for the fill, the inbox and the browser.
   - Each raised dial gets at least one reserved slot.
   - Hysteresis: a current pick keeps its place unless it falls under the bar or a rival beats it by 0.02.
4. **Own-dial gate (gate.go:38-43).** Raising an own dial must not switch on a hard filter. Make it a boost.
5. **Live matcher** (deliver.go:455-470): use the per-dial scores, or document why the index vector is still right.
6. **Explain.** Each pick shows which dial(s) lifted it, in one short pill ("ML +").

## Tests
- Property: raising dial A never lowers any job's score, never drops a job that clears the bar on dial B, and never takes B's reserved slot.
- Stability: nudging an unrelated dial by ±0.05 keeps at least 7 of the 8 picks.
- Replay of the owner's case with a fictional profile: ML at 0.6, then Frontend 0→0.6, keeps an ML Graduate job.
- calibrate: a weights-only save leaves the bar unchanged.

## Eval (.tsf/review/radar-v2/eval.md)
Replay 14 days of the archive with a fictional profile, sweeping each dial from −0.6 to 0.6 in 0.1 steps, and report:
- knock-outs of picks led by another dial (target 0);
- pick churn per step on an unrelated dial;
- whether picks led by the moved dial still rise;
- the above-bar count.

Then live on the e2e account: drag Frontend with ML high, record a video, and confirm the ML picks stay.

## Files
Lane radar owns:
- services/api/internal/steer/**, internal/core (calibrate), internal/httpapi/profile.go, fill.go, jobs.go, gate.go, deliver.go;
- web/src/lib/live.ts, rescore.ts;
- the Jobs Steer view (JobRadar/InboxView steer parts).

Search (services/api/internal/search/**) is NOT yours. make test-go test-web.
