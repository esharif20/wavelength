# Cover: what Cerebras is for, next (2026-12-05)

Tags: [V] read this session; [K] background, unverified; [E] my estimate.
Limits: no search engine, only curl. arXiv API and abs pages worked; vendor pages (Cerebras, Sudowrite, Wordtune, Lex) were not re-read, so treat them as [K].
Read: briefs cover-v6 and cover-v6-owner-0350, research cover-ux-2026, emphasis-steering, cover-axes-signal. Skimmed web/src/lib/spaceship file names only.

## Diagnosis
Owner's complaint ("feels like you've written it", "what is the point of Cerebras") is one fact: a spoke is a *rewrite the user cannot judge*. A Claude paste gives a whole letter in one go. Our fan gives one alternative continuation per spoke, with no reason to prefer it. Speed only pays when each fast call answers a question the user has, about THIS sentence, THIS requirement, THIS company, and the answer can be accepted or reversed in a gesture.

Budget maths [E]: 0.1p per call, £2.40/month is about 2,400 calls shared with Tailor. At roughly 8 calls a letter, 100 letters is 80p. So ~15 calls a letter is affordable; a call per keystroke is not.

## Prior art that matters
- DimSteer (arXiv 2610.04174, Oct 2026) [V abstract]: samples prompt-local completions, finds high-variance axes of variation, labels them, shows sliders with pole previews, diff and reset. Writers "recognise useful directions only after seeing alternatives". Supports our per-sentence, derived-axes direction, and warns that fixed sliders are weak. https://arxiv.org/abs/2610.04174
- Luminate (CHI 2024) [V]: LLM-derived dimensions and a grid of outputs. https://arxiv.org/abs/2310.12953
- ABScribe (CHI 2024) [V]: variations stored inside the text field, compared on hover; lower workload (d=1.20, n=12). https://arxiv.org/abs/2310.00117
- Scaffolding levels in co-writing (arXiv 2402.11723) [V title only]: how much the AI writes vs suggests changes ownership. Relevant to "feels like you've written it". https://arxiv.org/abs/2402.11723
- CoWriter (arXiv 2610.31277) [V abstract]: chat-and-canvas turns authors into passive supervisors, causing review fatigue and over-reliance; proposes proactive, staged co-authoring. https://arxiv.org/abs/2610.31277
- Spaceship upstream [V README]: look-ahead on Cerebras, 60 FPS re-stream, attention boxes. Its steering is demo-grade and ungrounded. https://github.com/chuanqisun/spaceship
- Narrix (2604.07643) [V]: strategies drawn from example texts. Supports style-from-example. https://arxiv.org/abs/2604.07643
- Cursor Tab, Lex, Sudowrite, Wordtune [K]: Tab predicts the next edit before you ask (the best "speed felt" pattern); Sudowrite offers multi-option "rewrite" and "describe"; Wordtune shows 5 inline rewrites of a selected sentence. None ground in a CV or a company. Verify before citing.
- Our own measurement [V, cover-axes-signal.md]: steered rewrites move the axis about 5 no-op SDs, 14 of 16 right direction; "away" is weak. So show a measured delta only above a dead band.

## Ranked ideas

### 1. Sentence triplet: select a sentence, get three previews at once
- Gesture: click or select a sentence. Three ghost variants appear in-line, stacked under it: Tighter, More specific (adds a number or named CV fact), Different evidence (swaps in another CV line). Hover previews in place with the word diff; click commits; Esc reverts.
- Beats a paste: targeted at one sentence, three real choices side by side, reversible, with the other nine paragraphs untouched. A chat rewrites everything or needs a prompt.
- Cerebras: 1 call returns all 3 (alts plain-text format), prefetched on sentence focus (hover 300 ms). About 0.1p, 0.3p if used heavily.
- Reuses: ladder/alts prompt, word diff (worddiff.ts, patch.ts, splice.ts), evidence swap data, claim check on commit only.
- Risk: three variants feel the same. Gate: reject any variant whose embedding is within a threshold of the original or of the others.

### 2. Gap ghost-question on the knob
- Gesture: when the sentence the knob sits at hits a requirement with no CV evidence, the knob shows a small "?" spoke with one question ("Any time you led a rota?"). Type a few words; the sentence is written around them.
- Beats a paste: Claude invents or hedges on gaps. This asks the one thing only the owner knows, then writes it in context. Honest and grounded, with a claim-check pass.
- Cerebras: 1 call to pick the question (can be precomputed in the Plan data, so 0 at runtime), 1 call to write. About 0.1 to 0.2p.
- Reuses: gap answers, requirement coverage, spoke slot, claim check.
- Risk: asks too often. Cap one per paragraph and only for must-have requirements.

### 3. Style learnt from the owner's example letter (prefix, not fine-tune)
- Gesture: drop the example letter once in Settings (not per letter). Every spoke, triplet and ending is written in that voice. A small "voice match" tick in the status row.
- Beats a paste: the paste already does this, so we must do it better: extract once into a short style card (sentence length, openers, banned phrases, UK spellings, contractions), reuse for every call at near-zero token cost, and enforce it with a local linter (no "I am thrilled", no em dashes, UK spellings). A paste drifts per run.
- Cerebras: 1 extraction call once (about 0.3p); then 0 extra calls, as the card is about 150 tokens in every prompt.
- Reuses: UK spelling post-pass, compact prompt, anti-slop word list.
- Risk: card is too generic. Test: blind-compare vs paste on 3 jobs.

### 4. Recruiter skim overlay (6-second read)
- Gesture: hold a key (or the status row word count) to dim everything but what a skim would catch: first sentence of each paragraph, numbers, named tools, company name. Underline the requirements each hit satisfies; show unmet ones as a dot row at the margin.
- Beats a paste: a chat cannot show which must-haves a skim actually lands. Concrete, checkable, no AI prose.
- Cerebras: 0 for the overlay (embedding match with bge-small, local rules for numbers and names). 1 optional call to propose the fix for an unmet requirement (0.1p).
- Reuses: requirement embeddings, PullBars data, claim flags as underlines.
- Risk: it looks like an ATS score. Keep it a view, not a number.

### 5. Ending and opener already there ("results exist before the press")
- Gesture: press Ending or Opener; text appears in under 100 ms because it was prefetched when the sentence completed.
- Beats a paste: no waiting, and 3 endings tied to the company hook, CV line and gap answer.
- Cerebras: 1 prefetch call per completed paragraph; discard when text changes. About 0.1p each; cap at 3 prefetches a paragraph.
- Reuses: v6 prefetch and cache, "ready" dot.
- Risk: wasted spend on stale prefetches. Debounce and key by text hash.

### 6. Scrub to fewer words
- Gesture: drag a sentence handle left; the sentence shrinks 100% to 60% with the word diff animating, dropping the least-required words first. Drag back to restore. Release commits.
- Beats a paste: continuous control and reversible; a chat gives 1 or 2 lengths.
- Cerebras: 1 call returns 4 to 5 compressions on focus (the v6 ladder, applied to length rather than axis). About 0.1p. Drag itself is free.
- Reuses: ladder cache, drag.ts, worddiff.ts, PullBar.
- Risk: compressions break grammar. Validate and drop any step that loses a numeric claim.

### 7. Company tone match by one hook
- Gesture: a small chip on the opening, "Match them", flips the opener between 3 registers drawn from their own copy (careers page and about text), for example plain, technical, mission-led. Shows the quoted phrase that drove it.
- Beats a paste: grounded in sourced company language, not a guess; you can see why.
- Cerebras: 1 call; reuses research hooks. About 0.1p.
- Reuses: "why here" research hooks, spokes.
- Risk: parroting their buzzwords is slop. Cap quoted phrases at 3 words and require a specific fact.

### 8. Type-ahead ghost text in owner voice
- Gesture: pause 400 ms mid-sentence; a grey ghost completes 6 to 12 words; Tab accepts.
- Beats a paste: it is writing together, not receiving. This is where Cerebras speed shows most (Cursor Tab for prose [K]).
- Cerebras: 1 short call per pause; a heavy user could make 30 a letter (3p). Needs a monthly cap.
- Reuses: textstream.ts, writer.ts, style card (idea 3).
- Risk: highest budget burn and risk of the "AI wrote it" feel. Gate behind idea 3; ship last.

### 9. Evidence-strength tick
- Gesture: none. Each sentence that claims something shows a thin tick: grounded in CV, partly, or unsupported. Click shows the CV line it matched.
- Beats a paste: Claude cannot tell you which lines it made up. This is a trust feature.
- Cerebras: 0 (embedding match plus existing claim check). Gemini claim check on commit only.
- Reuses: claim flags (already quiet underlines), CV bullet vectors.
- Risk: duplicates the claim underline. Merge into it rather than adding a mark.

### 10. Paragraph drag with re-flowed seams
- Gesture: drag a paragraph up or down. Only the first and last sentences of neighbours are rewritten to fit.
- Beats a paste: reorder without regenerating the letter.
- Cerebras: 1 call per move for seams. 0.1p.
- Reuses: segments.ts, layout.ts, splice.ts.
- Risk: low value for a 4-paragraph letter. Cut if schedule is tight.

### 11. Emphasis boxes that change what is picked, not just the words
- Gesture: box a word; the box size also biases which CV line and requirement the next spokes pull in.
- Beats a paste: control by pointing, not prompting.
- Cerebras: 0 extra; re-rank the spoke material, then the usual call.
- Reuses: boxes.ts, emphasis design (emphasis-steering.md).
- Risk: Spaceship boxes are prompt edits with no strength [V]; the effect may be invisible. Show the effect in the diff.

## Recommended top 3 for the next build
1. **Idea 1 (sentence triplet)**, with **idea 5 (prefetched)** as its mechanism. It answers "what is the point of Cerebras": three real, grounded choices exist before the click, on one sentence, reversible. The knob stays for write-ahead.
2. **Idea 3 (style card from the example letter) plus the local anti-slop linter.** This is how it beats the paste that the owner already does, and it costs one call. It also makes every other call better.
3. **Idea 4 (recruiter skim overlay).** Zero Cerebras cost, a new kind of control a chat cannot give, and it makes the requirement data useful without a panel.
(Idea 2 is the next after these; idea 8 only once 3 ships.)

## Cut from the current UI
1. **The multi-axis fan as a default** (the full 3 to 5 job axes with distance-as-strength). A rewrite along an "axis" is hard to judge; DimSteer's own finding is that people choose after seeing alternatives. Keep the knob for write-ahead; show 3 labelled previews (idea 1) in place of dragging into an abstract vector. Keep the axis code for the Plan tab.
2. **The live HUD measured bars on drag.** Our own test shows a no-op moves the bar by up to 0.045 at paragraph level, so a movement can look like steering when it is noise. Replace by the skim overlay, which is concrete.
