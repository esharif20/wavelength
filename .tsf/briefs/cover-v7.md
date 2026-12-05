# Cover v7: Cerebras follows what you select, no press (owner, 2026-12-05 ~04:40Z), which REPLACES the earlier v7 draft
Owner:
- "It shouldn't be a press sort of thing with Cerebras… Cerebras can understand through the context of what you want, the context of that sentence or couple of sentences. Or if you highlight certain things in that paragraph or even in the job description."
- "Pressing is a bit weird, not intuitive or seamless. You want it really seamless and real time. The vector thing was really cool; change it so it's more applicable."
- "We want to showcase the ability and the point of having Cerebras: it does really cool things and is useful and impactful."

## The design: the highlight IS the vector
1. **One gesture: select.** Select words in the letter, or a phrase in the job ad, and that is the steer. No buttons, no fixed labels (no Tighter/More specific).
2. **The job ad on screen.**
   - The ad text sits in the empty column right of the letter's rule.
   - The job's themes (C3 axes) are faintly marked in it as selectable.
   - Selecting an ad phrase steers toward it; selecting letter words emphasises them (boxes).
3. **Scope = one or two sentences.** Either those at the caret or selection, or (for an ad phrase) the letter sentence(s) nearest that phrase by embedding.
   - This must work on a FINISHED letter: the owner's case.
   - Never "only the text ahead of the knob".
4. **The rewrite streams IN PLACE as a word diff**, with Cerebras streaming tokens. The first changed words must show within about 1 s of the selection settling. This is the Cerebras showcase: the sentence visibly re-forms around what you highlighted, live.
   - Esc or ⌘Z reverts.
   - A failed claim check reverts itself, with a grey one-line reason.
   - Locked text holds.
5. **No evidence, no invention.** An ad phrase with no CV evidence shows the existing gap question inline instead of invented text. The answer saves (profile_evidence) and the rewrite then uses it.
6. **The vector display.**
   - Each highlight gets a thin fill showing measured coverage in the letter (embedding), which moves after the rewrite. Show "same" inside the dead band (no-op moves up to 0.045).
   - Holding the circle shows the owner's OWN highlights as spokes, for strength only: drag out = lean harder.
   - The job-axes fan stays available in the hold.
7. **Live mechanics.**
   - One streamed candidate per settled selection (settle ~250 ms), not four.
   - Cancel in-flight calls on a new selection.
   - Cache by sentence text + highlight set.
   - Put the fixed part of the prompt (CV, job, locked text) FIRST, so the Cerebras prompt cache hits. Spokes prompts are 5.6–7.1 KB today.
   - Break down today's 3.8 s rest-to-ready into rest delay, call and embed, and remove the waste.
8. **Style card from an example letter.** Build the extraction and the prompt use, but STORE NOTHING until the Lead confirms the owner said yes. Until then, keep it in the browser session only.
9. **Cost.** Log pence per selection. Target ≤0.15p, and at most ~150 selections a day inside the day share.

## Gate
On the live e2e account, on a FINISHED letter:
- select an ad phrase and the first changed words appear ≤1 s after settle, with no press;
- select letter words and the next rewrite leans on them;
- Esc reverts.

Record a Playwright video. Report pence per selection. Hover p95 ≤16.7 ms. UK English throughout.

The remaining 03:50 items (hover lag, UK English, the gap) finish first.

## The right column (owner, 05:05Z, screenshot: the letter fills the left ~45%, the right ~50% is empty)
"Make use of the empty space on the right, part of the vector stuff. Be clever and creative, but don't bombard with information. Genuinely useful things a general chatbot (Claude, ChatGPT) doesn't offer."

**What a chatbot can't do:** show WHY each sentence is there and WHAT the job still wants, linked live to the text. So the right column is a **Requirement map**, the job ad distilled and wired to the letter:
- **One row per job theme** (C3 axes, 3–6 rows, ≤3-word labels), aligned vertically with the paragraph that serves it best.
- **Thin curved links** (lib/spaceship/links.ts) from each row to the sentence(s) covering it.
  - Hover a sentence and its rows light up; hover a row and its sentences light up.
  - Uncovered rows are hollow, with a faint "not in your letter yet".
- **Each row's evidence in one line, on hover:** "from your CV: <bullet title>" or "gap: ask me". Click it to see the ad's own words for that theme. These ad phrases are what you SELECT to steer (v7 select-to-steer), so the column is the steering surface.
- **One "Why here" pin** at the top: the strongest company research hook, selectable to steer too.
- **Live movement:** each row's fill shows measured coverage and moves after a rewrite (honest: "same" inside the dead band). That is the vector display.

Nothing else: no scores in numbers, no paragraphs of text, and ≤6 rows. It collapses to a thin rail under 1200 px. The Focus mode hides it.

Gate addition: the shot at 1512 shows the column with links. The owner's question "what is this sentence doing here?" is answered by hover alone.
