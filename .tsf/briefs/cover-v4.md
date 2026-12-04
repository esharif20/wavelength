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

## Root cause to check first (Lead, from tailor logs 17:00-18:25Z)
- "research …: daily cover call budget spent" at 17:06 and 17:13. A per-call daily cap still gates research and checks. That is the likely reason all 29 sentences are "not checked" with 14 of 15 letters left.
- Four 429s on POST /cover/stream within 1 s at 18:21:55, i.e. a client retry loop on 429, which B forbade. Also "aborted waiting for an available instance" at 18:19 (tailor max instances).
- Trace which writer component a signed-in user gets: the focus view with "+warmth +technical +length" and "Checked: N unbacked" (CoverWriter.tsx:428). Find where C3's axes render on that path. If they never reached it, that is bug 3.
- Do NOT make "unchecked" neutral to hide a dead checker. Fix the gate so checks run, and keep unchecked visibly distinct ("checking…" / "not checked yet").

## D. Smarter than Spaceship: offer decisions, not knobs (after A to C)
A cover letter has a known target (the job's requirements), known material (CV bullets, research facts) and a truth limit. Use them.
1. **Plan before prose.** Before a letter is spent, show a short outline: each paragraph, the requirement it answers, the CV bullet it uses, and at most one company fact. Rank it from the match data and the embedder, with no model call. The user swaps or reorders, then writes. The Jobs-page Cover card previews this outline.
2. **Requirement cards are the control.** Each requirement shows one of three states: in the letter, evidence unused, or gap. Offer add / swap evidence / remove. Each action is one Cerebras rewrite of the affected paragraph, and PullBar confirms the measured move afterwards. Keep the C3 axes data under the hood.
3. **Source on hover.** Every sentence shows the bullet, requirement or fact behind it.
4. **Gap questions** ("Have you done X? Where?") store new user data. That needs the owner's yes, so do NOT build it. Leave a disabled stub only if trivial.

## Gate (replaces sample-only acceptance)
Sample shots, plus one full live run on the e2e account (password only from Secret Manager wl-e2e-password, never printed): open, plan, write, steer twice, reopen. That costs one letter. Report what the live run showed, with shots that show no owner data.

## E. Cerebras burn (owner 18:50Z: "how is it already spent?")
Today's counters (read-only): 40 fast calls for the owner = USD 0.104 of the 0.115 user-day share, so about USD 0.0026 a call. At the USD 1/month cap that leaves roughly 13 calls a day on average.
1. **Cut tokens per call.** Log input and output tokens per mode. A rewrite should send only the affected paragraph, its evidence bullet(s), the requirement and one fact, not the whole letter, CV and research. Keep the prefix stable so Cerebras prompt caching hits. Target at least 3x cheaper, and report before/after micro-USD per call.
2. **No speculative spend when the share is low.** Endings and hover previews run only while more than 50% of the user-day share is left, and the margin preview only on explicit hover dwell (≥400 ms), never on pass-over.
3. **Honest, plain messaging.**
   - When the fast share is spent, the status row says "Live rewrites paused until 00:00 · drafts still work". Never "Daily limit reached" while letters remain.
   - The endings chip hides rather than showing "no endings now: today's fast budget is spent".
4. **Plain claim flags.** A flagged sentence gets one quiet underline, with "Not in your CV: evaluating business requirements" on hover. There is no red "Sentence 7: No CV bullet or line in the ad shows Applicant's…" list in the panel; the panel shows just "1 claim to check" and links to it.

## The bar (owner, 19:05Z), which outranks everything above
The owner's current workflow: paste their example letter, a prompt with the job description, and their CV into Claude, and take the draft. Wavelength must give **far more control** than that, or the real-time work is pointless. In chat, every change is a re-prompt that rewrites the whole letter, loses the good parts, can't be aimed at one sentence, and gives no idea what is true. So build controls a chat can't give, in this order:
1. **Lock.** Click a sentence or paragraph to lock it, and no rewrite ever touches it. This is the single biggest gap versus chat.
2. **Aim.** Select any span and choose from the evidence it could use instead (other bullets or facts for that requirement). Only that span changes, in about 0.3 s, and the rest stays byte-identical. Show the span's before/after in place.
3. **Choose the evidence, not adjectives.** The outline and requirement cards decide which project goes where (D1 and D2).
4. **See truth.** Grounding on hover, with checks upgrading the marks (D3).
5. **Compare.** In-place variants for a paragraph: flip with ←/→, then accept.
6. **The example letter is the style anchor.** The owner's own example letter (already stored per user) sets voice and structure. Show "in your style" and never genericise it.
7. **Memory.** The owner's edits and accepted swaps persist and inform the next letter for a similar job.
Acceptance adds: lock survives 5 steers (test); a span edit changes only that span (test); the e2e run shows lock, aim and a variant flip.

## F. No AI slop, no overlap, no predefined controls (owner 19:10Z)
- **Stop slop in the writing.** Read ~/.claude/skills/stop-slop/SKILL.md and its references/ (a user skill; read it, don't install anything). Turn its rules into:
  - (a) a short ban list plus rules in the letter and rewrite prompts (cover.py, letter.py);
  - (b) a cheap local post-check that flags banned patterns in any generated sentence and triggers one retry of that span only.
  Count slop hits per letter on the sample before and after (target 0). Also apply it to UI copy you touch.
- **No overlap, good UI principles.** Nothing is ever drawn over text or controls: no knob gauge over Style rows, no tooltip over the letter body, no wrapped and truncated labels. Use the scaffold. Add a Playwright overlap check in your shots: bounding boxes of text nodes and controls must not intersect.
- **The red "Sentence 7" list must go** (see E4). One quiet underline per flagged claim, with plain words on hover.
- **Nothing predefined.**
  - Every control comes from the user's own text or the job: their highlights, evidence, requirements and research.
  - Emphasis (Spaceship's highlight, done better): the user highlights any span in the letter, CV, job ad or research, and it becomes an emphasis chip with a strength. Later rewrites allude to it, without copying it and within the claim checker. A live embedding meter shows how much each paragraph reflects it.
  - .tsf/research/emphasis-steering.md is coming with the mechanism; build it after lock and aim.

## Sound (owner 19:20Z: "the sound effects… we're still not using them when we need to")
Every interaction you add or touch plays a sound through the existing engine (cue() in web/src/lib/sound/engine.ts and sounds.ts; useSteerSound in jobs). Covered: drag tick and release, lock and unlock, accept and reject, a variant flip, an evidence swap, a claim flagged and cleared, a rewrite landing, and a limit reached. All gated by the header toggle, nothing on page load, at most one sound per 60 ms. Add a test that each of these handlers calls cue(). If a needed sound doesn't exist, add it to sounds.ts by synthesis, with no new audio files.
