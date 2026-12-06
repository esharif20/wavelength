# Tailor chip-steer live result, 2026-12-06 00:13Z (e2e, jobs 48926d and 14a4c7, fresh fast share)
- **Rewrites:** 2 of 6 chip clicks produced new words, at 7.5 s and 3.1 s; 4 showed a 'Not used' note. Keep, Undo and the PDF button all worked.
- **Logs:** two POST /tailor/steer returned 429 (app.py:345 'fast model is busy or its share is spent'), right after the share reset. That is Cerebras rate limiting (back-to-back clicks plus retries plus claim checks), not the day share.

## Fix
1. **Busy is not failure.** On a Cerebras 429 or busy, wait for Retry-After (or 0.8–1.5 s with jitter) and retry once, inside the request. Only a spent day share returns 429 to the web. Keep under CEREBRAS_PER_SECOND with a small per-process queue.
2. **Show it fast, check after.**
   - Stream or return the rewrite as soon as the model answers; the diff appears ≤1 s.
   - Run the truth guard (local, instant) before showing; run the claim check in the background, and if it fails, revert with the grey reason (as Cover does).
   - Keep stays disabled until the check clears (a small spinner on Keep).
3. **The right bullet, not the nearest.** For a chip, rank ALL bullets by (similarity to the requirement × evidence: shared skills/terms, CV grounding) and steer the best 1–2 that actually carry evidence. If none do, show the chip as 'no evidence in your CV' at once (no model call), with the gap question from Cover (profile_evidence) to add it.
4. **No double work.** One steer in flight per bullet: a new chip click cancels the previous one.

## Gate
Live on e2e after the deploy, on 2 jobs × 3 chips: time to diff p50 ≤1.2 s; zero 429s shown to the user; every chip either rewrites a bullet that has evidence, or says 'no evidence' instantly. Log the calls and pence per chip.

Files: services/tailor/steer.py, tailoring.py, fast.py (retry only) and their tests; web/src/components/jobs/TailorEditor.tsx, LiveRow.tsx, lib/tailorv2.ts. make test-py test-web. Commit on lane/tsteer, run ~/.config/herdr-app/mods/orchestration/harness/lanes/ready.sh, then send a ready line. The e2e live script is .tsf/review/cover-v6/live/v6.js (mode 'tailor <job>').
