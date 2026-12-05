# Cover v7: make Cerebras matter (after the 03:50 owner fixes)
Read .tsf/research/cover-cerebras-next.md.

The owner asked for the hold-the-circle fan of vectors, so it STAYS the main gesture. The research's point stands: speed only pays when the result already exists and answers one clear question.

1. **Sentence triplet (top priority).**
   - Click any sentence. Three in-line previews appear instantly: Tighter · More specific · Different evidence, each with a word diff. Pick one with 1/2/3 or a click; Esc keeps the original.
   - Prefetch the triplet for the sentence under the caret or hover (≥300 ms) in ONE Cerebras call, cached per sentence text.
   - "More specific" pulls a number or detail from the CV; "Different evidence" swaps in another CV line or a gap answer. All of it goes through the claim check on keep.
2. **Style card from the owner's example letter.**
   - In Profile or Plan: "Paste a letter you liked". One extraction call produces a short style card (sentence length, openers, formality, words they use and avoid), stored under the user's profile (owner-read-only rules as profile_evidence).
   - All Cover prompts include the card.
   - A local anti-slop linter (the stop-slop list + UK English pass) underlines offending phrases quietly, and clicking one offers the triplet.
   - **SCHEMA:** a new field on an existing owner-only doc. No new collection without asking the Lead.
3. **Recruiter-skim overlay.** A toggle in the status line. It highlights the requirement words a 6-second skim of the first third hits, and fades the rest. Embeddings and local rules only, no model call.
4. **Bars honest.** Measured bars move only when the change exceeds the dead band (no-op paraphrases move up to 0.045); otherwise the bar holds and shows "same".
5. **Emphasis boxes bias the spokes:** boxed words weight which CV line the next spokes pull in.

Gate:
- Triplet press-to-text ≤100 ms from the cache, live.
- Calls per letter logged, in pence (target ≤15 calls a letter, ≈1.5p).
- A video of the triplet, the style card and the skim.
- UK English throughout.
