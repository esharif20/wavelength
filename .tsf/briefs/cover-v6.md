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

## REVISION (owner, 00:45Z), which replaces the layout direction above; keep the speed work
Owner: "The layout can be easier to understand. Look at Spaceship IDE, you want something like that. The vectors were really cool: you just hold the circular cursor thing, adjust the different vectors, then select the different words you want emphasis on, big or whatever. The swap, lock and whatever is very confusing and doesn't feel useful; it feels weird and hard to understand as a user."

So the writer becomes the Spaceship surface, with our data underneath:
1. **One gesture.** The circular knob at the writing head is the main control (lib/spaceship: futureknobs.ts, hold.ts, fanaxis.ts, futurehud.ts are already ported).
   - Hold it and the fan of vectors opens.
   - Drag toward a vector to steer the text ahead along it; distance = strength.
   - Text before the knob is kept (Spaceship's semantics, which make an explicit lock unnecessary on the main surface).
   - Text after the knob re-flows live from the cached ladder (the speed work above), with no model call on drag.
2. **The vectors are the job's.**
   - The fan shows this job's 3–5 axes (C3; ≤3-word labels from the requirements, research and CV evidence), never warmth/technical/length.
   - Tone and length are the only fixed ones, as two small extra spokes at most.
   - The HUD shows the measured position on each vector as you drag.
3. **Emphasis by selecting words (Spaceship boxes; F's emphasis mechanism).** Drag over words to box them. Each box has a size: small, medium or big = touch, thread or motif. The text ahead alludes to boxed words more or less strongly. Boxes show as outlined words in the letter, with a size badge, and click to cycle size or remove.
4. **Off the main surface.**
   - The Lock / Swap evidence / Versions toolbar, the requirement-cards column and the outline are removed from the default view. They move behind one "Plan" tab (outline + cards) and a right-click menu on a sentence (Lock, Swap evidence, Versions) for power use. Keep their code and tests.
   - The default view is the letter, the knob, the fan when held, boxes, a one-line status row (words · letters left · checks) and nothing else.
   - Claim flags stay as quiet underlines.
5. **Teach by doing.** On first open, a 4-second ghost hold-and-drag of the knob animates once, then a one-line hint: "Hold the circle to steer · drag over words to emphasise".
6. **Sounds** on hold, fan open, the drag tick, release and box create/resize (the existing spaceship sounds.ts).

Gate (additional): a first-time user can steer without reading anything. Record a Playwright video of the ghost demo, then a real hold-drag and a box, all in sample mode and live. 60 FPS on drag. Press-to-text ≤100 ms from the cache.
