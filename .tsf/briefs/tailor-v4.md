# Tailor v4: intuitive, clear, impactful (owner, 2026-12-05 ~04:20Z)
Owner: "make the tailoring of the CV more intuitive and clear and impactful".

## What's wrong today (see .tsf/review/tailor-v3/dark1512-2-steered-hover.png)
- **Meaningless row figures.** Rows show "+43", "+9" or "no change", and a "no change" row still offers Accept/Reject.
- **Unreadable diff.** Highlights fall on filler words ("Wrote", "a", "for", "on"), so the user can't see what changed or why.
- **Disconnected controls.** The bars and Accept/Reject float in a separate column, far from their bullet, with big vertical gaps (bullets 3–7 have none).
- **No "why".** A change never says which job requirement it serves.
- **Red truncated refusal text** ("Closer version not used: it adds…").
- **Unexplained slider.** "Me ↔ Job" doesn't say what it does.
- **Mixed scales.** The header says "match 50 → 54", but the overview says "0.83 bar 0.69". Use fit.ts fitScore everywhere (60 = clears the bar).
- **Impact is invisible.** A 4-point bump in small grey text, with no sense of what the recruiter will now see.

## Build: one clear story, the CV as the surface (Spaceship-consistent)
1. **Header = impact.** One line:
   - "Covers 3 of 5 things this job asks for → 5 of 5 with these changes", with the five requirement chips beside it flipping from hollow to filled as changes are accepted;
   - the match ring on the fitScore scale (before → after).

   No raw cosines anywhere.
2. **Only meaningful suggestions.**
   - A bullet gets a suggestion only if its rewrite covers a requirement better, beyond the dead band, and passes the truth guard.
   - Others show plain, with no controls.
   - Order the suggestions by impact: requirement gained first.
3. **Inline, in the CV.**
   - Each suggested bullet shows its rewrite in place as a word-level diff: struck old words and inserted new words, with no highlighting of unchanged words.
   - Under it sits one small tag naming the requirement it serves ("→ Kubernetes in production").
   - Keep it / Undo (✓ / ↺) sit at the row's right edge on the same line. No far column.
   - Keyboard: J/K to move, Y to keep, N to drop.
4. **Steer a bullet the Spaceship way.** Hold a bullet's handle to open a small fan of the job's requirements this bullet could lean toward. Drag to a spoke to preview that rewrite from cache (Cerebras ladder, already TAILOR_FAST). Release keeps. This replaces the global Me ↔ Job slider. If a global control stays, label it "Closer to my words ↔ Closer to the job's words".
5. **Refusals.** Plain one-line grey text with a ⓘ ("Not used: it would claim a migration you didn't lead"). Never red, never truncated.
6. **The recruiter view.** One toggle shows the CV's top third as a recruiter's 6-second skim, with the requirement words it hits highlighted, before vs after. This is the impact moment.
7. **Export.** "Download tailored CV (PDF)" stays, enabled once at least one change is kept, with a count.
8. **Type and spacing.** Use the scaffold tokens (.kv, .pill, --panel-gap). Bullets at a 1.5 line-height with 8 px between rows, and no empty right column.
9. **Sounds** on keep, undo and fan, via the existing cue().
10. **UK English** in all rewrites (the cover lane adds a shared US→UK post-pass in the tailor service; use it).

## Gate
- Sample mode and live (e2e account, one real job):
  - a first-time user can say what each suggestion does and why;
  - no "no change" rows with controls;
  - all scores on one scale;
  - hold-to-steer previews ≤100 ms from the cache;
  - 60 FPS (p95 ≤17.5 ms on a prod build at 6x CPU).
- Shots under .tsf/review/tailor-v4/ at 1512, light and dark, plus a Playwright video of keep, steer and the recruiter view.
- make test-web test-py.

## Files
- Lane tailor owns:
  - web/src/components/jobs/TailorEditor.tsx, BulletDiff.tsx, LiveRow.tsx and JobRadar.tsx (if Tailor-only);
  - web/src/lib/tailorv2.ts;
  - services/tailor/tailoring.py and steer.py.
- Lane cover keeps cover/** and cover.py, and owns the US→UK post-pass; import it.
