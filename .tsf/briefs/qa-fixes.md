# QA fixes: Cover and Tailor, first-time-user clarity (2026-12-04 ~22:40Z)
Read .tsf/review/qa-final.md and its shots, then fix every P0 and P1, and the P2s where cheap. The owner's complaints are "confusing, don't know what's happening", "text too close", "empty layout", "overlap", "red text confusing" and "fixed labels". Use the scaffold (.ov .kv .pill .steps .expand, roles from the type pass) and stop-slop for UI copy. Every interaction gets a sound through cue().

Musts:
1. **Lock, aim and versions are discoverable.** The QA agent could not find them in sample mode, so a user won't either.
   - Selecting or hovering a sentence shows a small inline toolbar beside it: Lock · Swap evidence · Versions, each with its shortcut.
   - A first-visit one-line hint names them once.
   - They must work in sample mode, with canned data, so shots and tests can drive them.
2. **Outline** gets a one-line intro ("Your letter's plan: each paragraph answers one requirement with one CV line"). Show "No fact" rather than "None". Replace Up/Down/Remove with drag handles plus icon buttons that carry aria-labels and tooltips.
3. **One primary action per view.** Write note OR the current step's action is filled; everything else is secondary.
4. **Plain meanings.** Requirement-card states read "In your letter" / "In your CV, not used yet" / "Not in your CV". A flagged claim shows its reason on hover AND has a visible "1 claim to check" link that scrolls to it.
5. **Layout.** At 1512, Checks, Facts and Cards sit in a side column beside the letter, not in a long scroll below it. No void over 25% of a panel.
6. **Tailor.**
   - One number scale everywhere (0–100 match), matching Job overview: Job overview's raw "0.83 vs bar 0.69" becomes the same 0–100 with "?" for the maths.
   - The header is plain ("4 bullets can lean toward this job").
   - A row with no change hides Accept/Reject and says "Already a good fit".
   - Close the gap between bullets and sliders.
7. **Text.** Footer meta and section labels at 13 px or more.

## Constraints
- Files: web/src/components/cover/** (UI only), web/src/components/jobs/TailorEditor.tsx (after lane cover's step 1 lands; merge main first), the Job overview number display, index.css (append only), and their tests.
- Lane cover (t1gk) is building backend features and adds new components (fast-draft card, gap question, Tailor steer wiring). Do not edit services/**, the api, lib/cover*.ts or lib/tailorv2.ts. Merge main often, and keep both sides on conflicts.
- Verify: make test-web; shots in .tsf/review/qa-fixes/ at 1512 and 2560, light and dark, including the inline toolbar, a lock, a swap and a version flip in sample mode; an overlap check; fps.js p95 ≤ 17.5 ms.
- Commit on lane/qa and end with `lane qa ready <sha>: ready.sh PASS`.
