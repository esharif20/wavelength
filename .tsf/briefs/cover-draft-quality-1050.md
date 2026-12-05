# Owner, 10:50Z, live a6556dc: the drafted letter itself is broken (describe only; never copy the owner's letter text)
On a real job (a big bank, "AI Solutions" style role), the drafted letter showed:
1. **A leaked label.** A line "Version 1" above paragraph 1.
2. **A restated ad.** Paragraph 2 (~400 words) is a restatement of the job ad: "<Company> focuses on designing… The firm develops… You evaluate business requirements…". It repeats the ad's sentences, even repeats one block twice, talks about the role in the second person ("You evaluate…"), and says nothing about the applicant.
3. **Leaked meta-text.** At the end of that paragraph, the model's own reasoning: "The current draft repeats the company name and uses prohibited terms like robust. I will rewrite the entire…".
4. **A visible repair note.** The status line says "The writer stopped mid-sentence; the half sentence was taken out."
5. **A big blank gap** (~3 lines) between paragraphs 1 and 2 again.

Find which path produced it: Gemini draft, Cerebras fast draft, a spokes/select rewrite, or the "versions" mode (the "Version 1" label suggests the alts/versions output was pasted in raw). Use the tailor logs for the owner's job around 10:30–10:50Z (mode/kind lines only; don't log or copy the text).

## Fix at the root
- **Parse alts/versions output strictly.** Labels such as "Version N", "Option N" and "Spoke N" never reach the letter.
- **A no-meta guard on every model output** that enters the letter (draft, fast draft, spokes, endings, select): reject sentences that talk about the draft or the task ("I will rewrite", "the current draft", "prohibited terms", "as an AI", "here is", "version").
  - Retry once with the reason; if that fails, keep the previous text.
  - Unit-test it with fictional fixtures.
- **A no-restating guard.** A paragraph whose sentences mostly copy the job ad (high 4-gram overlap with the ad, or second-person "You <verb>" about the role) is rejected and regenerated. The letter is about the applicant, in the first person.
  - Use the existing 4-gram copy check; extend it to the ad.
  - No sentence repeated within the letter.
- **Prompt.** Make it explicit: first person, about the applicant's evidence, reference the company in at most one or two sentences, never restate the ad.
- **The "stopped mid-sentence" status** isn't for users: quietly finish the last sentence, or drop it without a message.
- **The paragraph gap:** find why it's back (saved-letter serve vs live draft) and fix it for good, with a test.

Gate:
- 5 fictional jobs (including a long bank-style ad), drafted live on the e2e account via the normal path AND the fast-draft path;
- zero meta lines, zero "Version" labels, ad overlap below the threshold, first person throughout, no gaps;
- report the letters' stats only (not full text) plus 1 sample-mode shot.

Files: services/tailor/cover.py, letter.py, fast.py and its tests; web coverEvents/coverstream only for the gap if needed. The lane cover2 builder (t1gt) owns web/src/components/cover/** and lib/spaceship/**: coordinate before touching web. make test-py test-web. Commit on lane/draft and run ready.sh. Ready lines.
