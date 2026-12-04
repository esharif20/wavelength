# Cover v4: clean, usable and useful (owner, 2026-12-04 18:20Z)
Owner, with screenshots of the live writer (focus view): "it's a bit confusing to use as a user; needs to be clean and usable like Spaceship AI, but more useful to users than it is now."

What the owner saw on the live build (bundle with 'steer once it rests'):
1. **Duplicated opening:** "I am writing to express my interest in the Junior Forward Deployed I am writing to express my interest in the Junior Forward Deployed Engineer position…" A rewrite or restream spliced its text onto a partial sentence instead of replacing it.
2. **"Checked: 29 unbacked":** every sentence gets a red dashed box, and the side list reads "Sentence N: No CV bullet or line in the ad shows not checked." Sentences that were *not checked* (B's settle/half-left rules) are shown as failed claims. See SpaceshipWriter.tsx:327 and :423, which lack the `unchecked(c)` filter line 91 has, and coverstream.ts:70.
3. **The old fixed knobs are still the visible controls:** "+warmth +technical +length" in the status row, and a knob pull labelled "technical: very detailed". C3's job axes aren't the main dials on this surface.
4. **A stream stops mid-letter:** "QuantumLoopAI's primary", then a big empty gap with the knob floating in it.
5. **Jargon and noise:** "¶1 85/60–90 ¶2 164/140–180…", 20+ "Sentence N:" rows, raw source chips everywhere.
6. **Weak writing:** paragraph 2 restates the company research ("EMMA serves 2 million patients… reduced by up to 80%") and never says what the candidate brings. The opener is the generic "I am writing to express my interest".

## Build
**A. Bugs first, each with a failing test.**
- (1) Splice: a rewrite replaces from its anchor and never appends to a partial sentence.
- (2) Unchecked is neutral: no box, not counted, never "not checked" in a reason. Only real unsupported claims are flagged, naming the claim words.
- (4) A stalled or ended stream never leaves a half sentence or an empty gap. Finish the sentence, or roll back to the last full one, and show the state.

**B. One clean surface (Spaceship feel: the letter is the stage, one control strip).**
- Status row: words · letters left · the job's axes as compact PullBars (C3) · Style · sound.
- Remove the fixed +warmth/+technical/+length chips and the old knob labels on this surface; tone and length live only under Style.
- The side panel uses the design scaffold (.ov, .kv, .pill, .expand) and holds three things:
  - **Checks:** one line, "All claims backed by your CV" or "2 claims to check", with those listed.
  - **Facts used · n:** each fact links to the sentence that uses it; sources sit in a fold.
  - **Axes:** what each one leans on.
- No ¶ counters, and no per-sentence list for passing sentences.
- Red outline only on a flagged sentence; hover gives the reason.

**C. More useful letters (services/tailor cover.py and letter.py prompt).**
- No generic opener. Open with the strongest match between the candidate's evidence and this job.
- At most one company fact per paragraph, and each fact used must be tied to the candidate's own evidence: why it matters to them and what they'd bring.
- Paragraphs build on the axes' evidence.
- Keep the owner's letter structure and the per-user prompt.
- Measure on the sample: claim-check pass rate must not drop, and count generic-opener sentences (target 0).

## Constraints and verify
- Files:
  - web/src/components/cover/**, web/src/lib/cover*.ts, web/src/lib/coverstream.ts, web/src/lib/spaceship/**, and their tests;
  - services/tailor/cover.py, letter.py and their tests.
- Fictional data only. Never use the owner's CV or screenshots in fixtures.
- Verify:
  - `make test-web test-py`;
  - Playwright shots in sample mode at 1512 px under .tsf/review/cover-v4/: open, while writing, steered, and a flagged claim;
  - the fps.js flow on a prod build: PullBar p95 ≤ 17.5 ms.
- Commit on lane/cover and end with `lane cover ready <sha>: ready.sh PASS`.
