# Tailor chip-steer on unseen jobs: still failing (Lead live run, 438e3a6, e2e)
`node .tsf/review/tsteer-live/run.js 081ded13d246a80c,19a7dc22fa3b8be3,5135d22424448852,c2e89d8c44884af3`
1. **Missing buttons.** 081ded and 19a7dc never showed a non-background chip within 120 s. Find out why: first-open tailoring not generated or failed, no reqs, or all chips classed as background? Fix the cause. A job always shows its requirement chips (or a clear reason) within about 10 s of opening.
2. **No keepable rewrites.** On 5135d2 and c2e89d, 0 of 4 steerable chips gave one. Each click ended in 2–3 "Not used" notes:
   - "it adds SQL, which isn't in your CV";
   - "it adds 'individual coaching', 'technical support'";
   - "nothing in this bullet speaks to that requirement".

## Fix
- **Bullet choice.** The ≥0.45 floor lets everything through on bge-small, so ranking must lean on term overlap: requirement terms or synonyms present in the bullet, then cosine. Try at most the best 2 bullets. If neither shares a term, the click ends at once in one line: "Your CV has nothing on <X> yet", plus the gap question (as a no-evidence chip). No model call.
- **One repair round.** When the claim check refuses a rewrite for added terms, retry once with the reason in the prompt: "Do not add: SQL, technical support. Reframe only facts already in the bullet." Same for the local guard. Only after that, "unchanged".
- **One outcome per click.** Exactly one visible result: the rewrite (Keep/Undo), or one plain line saying why not. No pile of "Not used" notes from other bullets; clear the previous click's notes.

## Gate
Run run.js on those 4 jobs plus 48926d883cea1db4 and 14a4c7d22b143e88 (e2e, live, after my deploy):
- 0 jobs without chips;
- every click ends in exactly one outcome;
- of the chips sent to the model, at least 60% end in a checked, keepable rewrite;
- p50 time to the first visible result ≤1.5 s, including a repair round;
- report pence per chip.

Files: services/tailor/steer.py, tailoring.py, app.py (steer route) and their tests; web TailorEditor.tsx, LiveRow.tsx, lib/tailorv2.ts. make test-py test-web. Commit on lane/tsteer2 and run ready.sh. Ready line, then I deploy and you run the gate.
