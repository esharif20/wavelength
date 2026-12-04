# Tailor CV: what the user sees, why it confuses, one redesign (2026-12-04)

Read-only. Sample mode only, no CV. Shots (1512x982) in `.tsf/research/tailor-ux/` (01 jobs, 02 job, 03 tailor, 04 step 5, 05 spider, 06 cover chips). [V] = read in code, [E] = estimate. No latency log for the ladder exists in the repo; the only timing is the UI copy "under a minute".

## 1. The flow today
1. Shortlist a job. The api publishes `tailor.requests`; the tailor worker `handle()` builds the ladder in the background (no click involved) [V].
2. Server `build()` [V]: screen job into requirements (max 20), embedder (bge-small) picks up to 8 bullets, LaTeX `/measure` gives each a line budget. Gemini writes 4 rewrites x 3 candidates per bullet (3 bullets per call). Gemini then checks claims, shortens over-budget lines, re-checks. A guard (new tokens) plus the claim check replace any failed version with the original. The embedder scores `fit` and `draws_on` (nearest CV bullet). Stored per job; cached by cv_hash and job_hash.
3. User presses Tailor CV. Pending: one disabled dial and "This takes under a minute", polled every 3 s. Ready: a ready sound and "Ladder ready: five versions of each bullet" [V].
4. Editor (03/04): left, Bullet 1..4 chips ("0/4 decided"), one Me to Job dial (5 steps, local, no model), "Covers" chip, the bullet as a red/green diff, a line "Closer +0.25 . 2 lines (1 allowed)", "Show the maths", Accept step N / Keep my original, then four bullets in a list. Right, a paper preview with the changed bullet bar. Header: PDF/Text, "Lean all bullets" (opens a requirement spider), "Show .tex", Render PDF.
5. Spider (05): up to 8 requirement spokes. Dragging one runs `pickSteps` (no model): per bullet, the passing, in-budget step whose `addresses` weights sum highest; ties keep your wording. Sets every bullet's choice at once; Undo drag / Reset.
6. Accept: per bullet, in local state only. Auto-render 1 s after a change (real mode; the sample has no latex). Render PDF posts choices to `/render`, which compiles with the picked texts. Exit: Download PDF, Download .tex, Mark applied (state only; nothing is sent to the employer). Choices are not saved: closing loses them [V: `useState` only].

Models: Gemini (all ladder writing, claim check, shorten, parse; 4096-token output cap). Cerebras (qwen-3.8-27b via Gate, redacted) only in `/cover/stream` rewrites: first word 0.42 s on Gemini vs the Cerebras target of about 0.3 s (final-2). Drag, accept and spider: zero model calls.
Timings: ladder "under a minute" [UI copy, E: 2 to 4 Gemini calls plus claim calls plus 1 to 2 LaTeX measures]; PDF 3.2 to 3.7 s (final-2); drag 12 to 17 ms script (lag trace).

## 2. Top confusions (first-time user)
1. Nothing says what Tailor CV is for. No sentence: "rewrite my bullets toward this job, truthfully". The page opens on a dial, not an outcome.
2. "Me <-> Job" with "Step 5 of 5, closest to the job" is jargon; the user does not know the other 4 steps were written in advance or that nothing is sent.
3. Wait is blind. A disabled dial and "under a minute". No progress per bullet, nothing to read.
4. Only 4 of 8 bullets get a chip ("Bullet 1"). Why these four? The CV is hidden in the same-named list; there is no mapping from "Bullet 3" to the paper line except a faint bar.
5. The score is a number with no scale: "Closer +0.25" (cosine fit, not a percent) and "0.83 against a bar of 0.69" in the Why panel is a different score. Neither says the CV's overall match.
6. Refusals are silent or late: the top step is often refused (e2e-live: 31 of 59 claims passed) and the dial snaps back to a lower step with text under the diff.
7. Two vocabularies: "step" vs "version" (alternatives, cycled with a wheel nobody discovers), "dial" for both the ladder and the spider.
8. Next action unclear: Accept step 5 vs Keep vs Render PDF vs Mark applied; "N/4 decided" has no "done". The PDF tab is disabled until render, and the sample shows nothing for it.
9. Spider: "Lean all bullets" is a verb with no object; dragging a spoke changes every bullet but the spider shows no bullets, only a shape. Labels are requirement sentences cut at 38 chars. The polygon is weights the user set, not what the CV covers, so it never shows a before and after.
10. Vectors: `draws_on` (nearest CV bullet, score) is hidden in "Show the maths". The embedding is never visible.

## 3. Where the spider/vector fails to explain
- It is an input, not a readout. The user drags a weight, but the job's pull on the CV (coverage per requirement) is not drawn. Two polygons are missing: CV before vs CV after, per requirement.
- A spoke has no link to bullets: no highlight of which bullets move when a spoke grows.
- Magnitude has no unit: weight 0 to 1 and fit deltas of 0.25 look alike.
- It lives in a separate full-width pane that hides the bullets and the paper (05), so cause and effect are never on screen together.

## 4. One redesign: "Tune the CV"
Principle: one page, the CV is the page. No dials to find first.
- **Header**: a single match ring: "Match 62 -> 81" (CV vs this job: mean over requirements of best coverage; same embedder score as `fit`, scaled 0 to 100). It animates as bullets change. One line under it: "Your CV, pulled toward Ferrous Labs. Nothing invented." Done count removed.
- **Body (replaces the three panes)**: the CV bullets as a column, all 8 shown at once. Each row: left, a thin pull bar (0 to 100) with two ticks, before (grey) and now (cobalt), which slides as the row changes; right, the live text with word-diff (green in, struck out). Requirement chips sit under the row only for what it now covers (lit) or could (hollow).
- **One steering control, on the page**: a single Me <-> Job slider above the list moves every row at once (rows reflow in a stagger, 30 ms apart). Per-row: drag its own bar to override; a row with a tick is pinned. Requirement spokes become a strip of 8 horizontal meters on the right: each shows covered before/now; dragging one lengthens it and the rows that serve it glow. This is the spider as a readout, so cause and effect sit side by side.
- **Accept**: per-row check and X (J/K keys), plus "Accept all passing". Refused steps stay visible as a ghost row with a red edge and the reason in 3 words ("adds Kubernetes"); never a silent snap-back.
- **Exit**: one button "Make PDF", then the PDF replaces the list in place (double-buffered, 1 s). Choices persist per job (save to the tailoring doc) so a return resumes.
- **Wait state**: skeleton rows appear at once from the original bullets; each fills as its ladder lands (Firestore listener, or poll per bullet), with the match ring climbing. Copy: "Writing 8 bullets" only.
- **Vector view**: tap a row to open "Drawn from": the CV bullet it nearest-matches (`draws_on`), the requirement chips, and a 2-D map (dots: your bullets, stars: requirements; the row's arrow goes from original to now). One view, no maths drawer.

### Cerebras vs Gemini (redaction via `fast.redact`, already built)
| Step | Today | Proposed |
|---|---|---|
| Per-bullet live re-write while steering (free text to tone, "more Kubernetes") | none (precomputed) | **Cerebras**: 1 bullet in, 1 out, about 60 tokens; first word 0.3 s, whole under 0.5 s [E]. Show it as a streaming candidate; it is a draft until checked |
| Truth guard (token check) | local | stay local, run on every Cerebras draft at once (ms) |
| Claim check (does it assert more than the bullet?) | Gemini batch | **Gemini**, run in the background after the stream; the row shows "checking" then a tick or red; Accept is blocked until it clears. Cerebras must not mark its own work |
| Initial ladder | Gemini | stay Gemini (quality, structured, 36 candidates) or try Cerebras for the first-pass 4 steps and keep Gemini for checks; the wait could drop from about a minute to a few seconds [E] |
| Shorten over budget | Gemini | Cerebras is fine (cheap, local length check decides) |
| PII | n/a | Redact name, contact, links, and employer names stay (they are the facts the claim check needs: send them only to Gemini EU; to Cerebras (US) send the bullet with employer replaced by a token, restored after) |
Open risk: Cerebras gating (60 rpm, USD 1 a month shared cap, free-tier 5 rpm on gpt-oss). A tailor session of 8 bullets x a few steers fits only with a per-user cap (bullet drafts count against the same ledger as cover rewrites).

## 5. Cover note dials (+warmth, +technical, +length)
Today (06): three tiny mono chips under the letter, each a dial with no visible effect; the effect is the next rewrite.
- Each chip becomes a 56 px meter with a signed bar (centre = off; left or right = direction and strength) and the value.
- On drag, the sentences the dial will touch get a 2 px left rule in the dial's tint, brighter for a stronger pull; the three tints stack where they overlap. A 12 ms tick shows before the model answers (client-side: embedding-free, using sentence features: warmth = pronoun and exclamation words, technical = tokens from the job's requirements, length = word count).
- After the Cerebras rewrite lands, the bar shows the measured shift (for example technical +0.3, from `draws_on` scores of sentences against CV bullets), a small arrow where intended vs actual differ. Words diff as in Tailor.
- Vectors: a 3-axis mini radar (warmth, technical, length) with two dots (before, after) sits beside the letter, the same grammar as the Tailor row bar. Shared component: `PullBar`.

## 6. Order of work
1. Ring plus 8-row list plus Accept-all (no new backend). 2. Persist choices; per-bullet streaming skeleton. 3. Requirement meters as readout (needs per-requirement coverage, a cosine already computed in `build()`). 4. Cerebras per-bullet steer plus Gemini background claim check. 5. Cover dial meters.
