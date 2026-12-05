# Radar Steer: moving one dial knocks out jobs that match another dial
Read-only diagnosis, 2026-12-05. Paths are relative to the repo root.
## Code path, from dial release to picks
1. **Web:** releasing a dial calls `IdleStage onCommit` → `patchProfile({weights})` (`web/src/components/jobs/InboxView.tsx:590,454`) → `PATCH /profile`.
   - While dragging, the list is re-ranked in the browser: `rerankPool` (`web/src/lib/live.ts:52-62`) runs `rescore` (`web/src/lib/rescore.ts:27-45`) on every job, sorts by score, then cuts at `today = pool.slice(0, top.length)`.
2. **Server:** `PatchProfile` (`services/api/internal/core/profile.go:407-503`) → `putProfileSub` → `calibrate` (`profile.go:180`).
   - `calibrate` sets the bar at the **k-th best of the month under the newly steered vector** (`core.go:277`, with k = `DefaultProfilePickK` = 60 at `core.go:257`).
   - It then writes `index.Entry{Vec: Steer(base, w)}` (`core.go:348-350`), and a refill is queued (`httpapi/profile.go:613`).
3. **Steered vector:** `Set.Steer` (`services/api/internal/steer/steer.go:143-165`) computes `q = normalise(b + Σ_curated w_i·d_i) + Σ_own w_j·d_j`.
   - Curated dials come from `radars/tech.json`. Infra is `platform`. Robotics is not in `tech.json`, so it is an own (additive) spoke.
   - Each dial direction is a **contrast**, `d = normalise(mean(pos) − mean(neg))` (`lab/steering.py:5-8`, `radars/build_vectors.py`). For example, Frontend is "frontend vs backend and systems".
4. **Fill:** `score = e·q` (`fill/fill.go:185`, `q` from `search/search.go:138`). Above bar means `score ≥ bar` (`fill.go:186`). Picks are the top 8 of that set, reordered by CV evidence (`fill.go:205-212`).
5. **Inbox:** the live score is `e·q` (`spokes/spokes.go:450`).
   - A delivered job whose new score is below the new bar is **dropped** (`core/jobs.go:500-501`).
   - The rest are sorted by score (`jobs.go:537-542`) and the Top is cut at `DailyCap` (`jobs.go:549`).
So yes: there is one summed, normalised query vector, ranked by cosine, with a rank-calibrated bar and a top-N cut. Each of those three stages is zero-sum.
## Measured: the dial directions are not independent
Dot products d_i·d_j from `radars/vectors/tech/*.embed.f32` (384-d, unit vectors):
| pair | d_i·d_j |
|---|---|
| frontend·platform | **−0.596** |
| frontend·data | −0.255 |
| frontend·security | −0.222 |
| frontend·research | −0.144 |
| frontend·ml_ai | −0.126 |
| ml_ai·research | +0.383 |
| ml_ai·data | +0.305 |
| platform·security | +0.297 |
Raising Frontend therefore partly means "less backend, ML, data and infra". An ML graduate posting sits on the backend/systems side of the Frontend axis, so e·d_fe < 0 for it.
## Root cause: three stacked zero-sum stages
1. **Signed contrast dials in one vector** (`steer.go:150-156`). The term w_fe·(e·d_fe)/Z is negative for ML, infra and data jobs. Raising Frontend actively subtracts from them; it is not only a boost for frontend jobs.
2. **A rank bar recalibrated on every weights PATCH** (`profile.go:180` → `core.go:277`). "Above your bar" stays at about k by construction (64 shown vs k=60; that link is inferred). Every job a dial lifts in must push another out, and the job pushed out is the marginal one, whichever dial it matches.
3. **A top-`DailyCap` cut with no stickiness** (`jobs.go:549`, `live.ts:56`). The order is deterministic, not random, but a pure top-8 is zero-sum. `jobs.go:500-501` then hides a delivered job outright once it drops under the new bar, which is why it "disappears" rather than "moves below".
**Worked example (inputs assumed; I had no job or base vectors).** Take b unit with b·d_i = 0, w_ml = 0.6, and the real d_fe·d_ml = −0.126.
- With w_fe = 0, Z = √1.36 = 1.166. The ML Graduate scores 0.70, so its numerator is 0.816.
- With w_fe = 0.6, Z² = 1 + 0.36 + 0.36 − 2·0.36·0.126 = 1.629, so Z = 1.276 (×0.914).
- ML Graduate: 0.816/1.276 = **0.64** from Z alone. With e·d_fe = −0.05 it becomes (0.816 − 0.03)/1.276 = **0.62**.
- A frontend job that also started at 0.62 (numerator 0.723, e·d_fe = +0.25) becomes (0.723 + 0.15)/1.276 = **0.68**. It overtakes the ML Graduate.
- Relative to that rival, the ML Graduate loses 0.6·(0.25 + 0.05)/1.276 = 0.14. Because the bar is a rank and the cut is top-8, it drops out.
## Verdict on each hypothesis
| hypothesis | verdict |
|---|---|
| One summed vector rotates away from ML | **Confirmed**, and worse than rotation: the dials are signed contrasts, so a raised dial penalises its "versus" side. |
| Renormalisation shrinks the other dials | **Partly.** 1/Z scales the base and curated terms of every job equally, so under a calibrated bar it cancels in rank. It still matters in three places: (a) a manual bar (`PickK == ManualBar`, 0.69); (b) the shown score and its "Strong" label; (c) own spokes, which are not divided by Z (`steer.go:157-162`), so raising any curated dial shifts rank toward Robotics and other own-spoke jobs. |
| Fixed bar applied to the steered score | **Confirmed in a rank form.** The bar is re-derived from the steered vector on every release (`core.go:277`). It is the same mistake: the bar should not move with the dials. |
| Top-N re-drawn at random | **Rejected**, the order is deterministic. But the order changes on every move, and nothing keeps incumbents in place. |
| Centring origin moving | **Not the cause for Frontend.** The gate keys only on own spokes with w > 0 (`verdict/gate.go:38`). `ownDirs` reruns on each PATCH (`profile.go:179`); I did not verify it. |
| Hysteresis missing | **Confirmed** in `live.ts:56`, `jobs.go:549` and `fill.go:186`. |
| Dials at 0 still penalise | **Rejected.** `ids()` skips x == 0 (`steer.go:134`). |
## Other errors in the same family
- **Infra vs Frontend are near-opposites** (−0.596). Raising either one knocks out the other's jobs.
- **Correlated dials double-count:** ML with Research (0.383) and ML with Data (0.305). Raising Research quietly boosts ML, and the per-dial explanation w_i(e·d_i)/Z hides this.
- **Raising an own dial from 0 switches on a gate** (`gate.go:38-43`, `verdict.go:129-130`). Every job not near some positive own phrase is hidden, unless its title is a `StrongTechTitle`. Adding a dial can therefore remove jobs that match the curated dials.
- **Curated and own dials are on different scales.** Own dials are added after normalisation and curated ones before, so the two kinds trade against each other.
- **Dials with no evidence:** e·d_i is not centred on the job archive, so a dial shifts every job by about w·μ_i/Z. That is noise under a rank bar and a uniform drop under a manual bar.
- **Picks disagree between paths:**
  - fill picks by evidence among those above the bar (`fill.go:205-212`);
  - the Inbox Top is by score (`jobs.go:537-549`);
  - the browser reorders only the first `EVIDENCE_TOP` by evidence (`live.ts:57-59`).
  So "Picked 8" (fill stats) need not be the 8 shown.
- **Score words such as "Strong"** are absolute score vs bar, so they change with Z even when the rank does not.
## Research (all background knowledge; nothing was fetched)
- **PinnerSage** (Pinterest, KDD 2020) and the multi-interest models MIND and ComiRec: keep one embedding per interest, retrieve and score per interest, then combine with max or a weighted mix. An averaged vector lands between interests and serves none of them.
- **Search engines** (for example Elasticsearch `function_score` with "should" clauses and `boost_mode: sum`): hard filters plus soft, additive, non-negative boosts. Matching any facet raises the score; not matching a facet costs nothing (soft-OR).
- **Production job search** (for example LinkedIn's GLMix-style rankers): eligibility is decided separately from preference ranking. Preferences are boost features, not filters.
- **MMR** (Carbonell and Goldstein, 1998), plus per-interest quotas or round-robin slots: these keep each declared interest represented in the top N.
- **Hysteresis** (sticky ranking): an incumbent keeps its slot unless a challenger beats it by a margin. This stops churn near the cut.
- **Explanations** stay exact when the score is a sum of per-dial terms. The current /Z terms add up, but each one moves when any other dial moves.
## Recommended fix
**Formula.** Let s_i(e) = (e·d_i − μ_i)/σ_i, where μ_i and σ_i are the median and IQR-based spread of e·d_i over the archive window. They are stored per concept and recomputed nightly.
  score(e) = cos(e, b) + Σ_i w_i · max(0, s_i(e)) · κ
- κ ≈ 0.05 puts one full dial on the same scale as the cosine spread.
- There is no normalisation and no Z. Curated and own dials are treated alike.
- A negative w_i penalises only the concept side (s_i > 0); it never rewards the "versus" side.
- So ∂score/∂w_A = κ·max(0, s_A) ≥ 0. Raising a dial can only add.
**Bar.** Calibrate it on **cos(e, b) only** (k-th best by base). Recalibrate on CV change and nightly, **never on a weights PATCH**.
- Above bar: base ≥ bar, OR (base ≥ bar − δ AND max_i w_i·s_i ≥ τ).
- That is a soft-OR, so membership is monotone in every w_i ≥ 0.
**Picks.** Run one shared selector, `core.SelectPicks`, used by fill, Inbox and `live.ts`:
1. For each dial with w_i > 0, reserve a slot for its best job by base + w_i·s_i·κ, with slot counts proportional to w_i and at least 1.
2. Fill the remaining slots by total score.
3. Apply hysteresis: an incumbent pick stays unless it drops below the bar or a challenger beats it by m = 0.02.
4. Show a job that falls under the bar as "below", never silently drop it (change `jobs.go:500-501`).
**Files to change:**
- `services/api/internal/steer/steer.go`: `Score`, `Explain` and `Rescore` move to the clipped additive form. Keep `Steer` for query-text search only.
- `web/src/lib/rescore.ts`: mirror the Go change and keep the 1e-6 contract.
- `web/src/lib/live.ts` (`rerankPool`): slots and hysteresis.
- `services/api/internal/core/core.go:264-291` and `profile.go:180`: bar on base, skipped on weights-only changes.
- `services/api/internal/fill/fill.go:185-247` and `core/jobs.go:500-549`: use `SelectPicks`.
- `radars/build_vectors.py`, or a nightly job: store μ_i and σ_i.
- `verdict/gate.go`: own dials boost; they no longer gate, unless "only these" is chosen explicitly.
- Matcher: live matching scores `e·q ≥ Threshold` from `index.Entry.Vec` (`deliver.go:455-470`, `core.go:348-350`). It needs base·e plus the per-concept dots (`EventDots`) instead. Check the external matcher service as well.
**Tests to add:**
- `steer_test.go`, property test (`testing/quick`): over random b, d_i, jobs and weights, for A ≠ B and Δ > 0:
  - raising w_A never lowers any job's score;
  - it never removes from above-bar a job with base + w_B·s_B·κ ≥ bar;
  - it never evicts the holder of B's slot.
  - When w_A < 0, only jobs with s_A > 0 may move.
- Picks stability: jitter an unrelated dial by ±0.05; Jaccard(picks) must be ≥ 7/8. Add this to `steer_test.go`, and as a live.ts test, `live.test.ts`.
- `steer_replay_test.go`: the owner's case. With ML at 0.6, moving Frontend from 0 to 0.6 keeps "Machine Learning Graduate" in the picks.
- `calibrate_test.go`: a weights-only PATCH leaves Threshold and BarAt unchanged.
- Go↔TS parity at 1e-6 for the new score.
**Eval** (in the style of `search_eval_test.go`; replay the 14-day archive with the owner's profile). Sweep each dial over [−0.6, 0.6] in steps of 0.1, with the others at the owner's values, and report:
1. **Collateral eviction:** the share of picks whose top dial is not the moved one and that leave on a positive move. Target 0; today it is expected to be above 0.
2. **Churn:** 1 − Jaccard of the picks per 0.1 step on an unrelated dial.
3. **Responsiveness:** the share of picks led by the moved dial after raising it, which must still rise, so dials keep their effect.
4. The above-bar count across the sweep.
5. Precision@8 against the owner's keep/skip labels, before vs after.
