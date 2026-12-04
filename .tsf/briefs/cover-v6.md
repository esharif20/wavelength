# Cover v6: make the speed felt (owner, 2026-12-05 ~00:20Z)
Owner: "It just feels like you've written it, cool, nice animation. It's a bit laggy when I press Ending and it doesn't feel that useful. And the vector things… it doesn't feel like you have that. What is the point of Cerebras?"

Live evidence (tailor logs 23:50 to 23:54Z, owner session):
- **Every POST /cover/axes returned 503**, 12 or more times. So the owner has NEVER seen the job dials. The batching fix in 7d676a3 is deploying now; verify it live first.
- **Ending took 1.69 s**, fetched on press (mode=variants kind=ending in_bytes=6652, so the compact prompt was not used for endings).

Diagnosis: with click, wait, replace, 0.3 s feels the same as 0.5 s. Speed only pays when the result exists before the press (Spaceship's look-ahead buffer). Add no new controls this round.

## Build, for the paragraph in focus only
1. **A ladder in one call.** When a paragraph gains focus (hover ≥300 ms or the caret), ONE Cerebras call returns about 5 steps of that paragraph along its top job axis, in the alts plain-text format with the compact prompt. Embed the steps once.
2. **Drag scrubs the steps.** Dragging the axis PullBar (or the paragraph's margin handle) swaps between the cached steps with the word diff animating, as Tailor's ladder does. No model call on drag, 60 FPS. Release commits; locks hold; the claim check runs on the committed step only.
3. **The vector display is the existing requirement cards and PullBars.** Their measured bars move live during the drag, from the steps' embeddings. No new chart.
4. **Endings are ready when the sentence ends.** Prefetch them with the compact prompt as soon as a sentence completes in the focused paragraph, so pressing Ending is instant from cache. Show a "ready" dot on the chip when cached.
5. **Budget.** Section E's 50% rule relaxes for the focused paragraph only. Log kind=ladder and kind=ending with bytes and micro-USD. Take today's real cost per call from the live log and write it to cover-spend.md.

## Gate
- Measured live on the e2e account:
  - axes return 200 on 3 jobs, including a long-requirement one;
  - press-to-text ≤100 ms when cached, for both Ending and a dial drag;
  - drag p95 ≤17.5 ms on a prod build.
- Report the micro-USD per focused paragraph. If that exceeds 3 calls a paragraph, stop and report.
- Shots plus a short screen recording (Playwright video) of a drag scrubbing a paragraph, under .tsf/review/cover-v6/.
