# Cover v3: steerable at first sight, metered in letters (owner, 2026-12-04)

The owner said:
- "I barely did anything with the cover note, so how did it run out so quick?"
- "When it runs out, it just seems like it's not working at all."
- "You can't do the vector stuff that happens in Spaceship IDE, or it's hard to do it."

Read .tsf/research/cover-steering.md and its shots (sample mode, 01 to 08) first. It is the first-use walk this brief builds on.

## A. Find the spend (do first; write the answer to .tsf/research/cover-spend.md)
Evidence:
- The owner's counter `usage/cover_{uid}_2026-12-04` reached 40/40 in one burst, eight `/cover/stream` 200s from 12:31:14 to 12:32:17 (three inside two seconds), then 429s.
- At 12:31:31 the budget transaction (deps.py:323) hit a Firestore 409 contention, then "Truncated response body".
- At 03:49 a stream of 429s arrived every few seconds. That looks like a client retry loop.

From the code (cover.py modes and Budgeted calls; SpaceshipWriter.tsx and lib/spaceship streams fired on open and per gesture), list:
- how many budgeted calls one Cover open spends with no gesture (note, prefetch, prewrite, variants, research, checks);
- the calls each gesture spends;
- whether a 409 or truncated stream still spends calls;
- whether anything retries after a 429;
- whether a Cerebras rewrite is refused once the Gemini cover cap is spent (the cheap path gated by the expensive cap).

## B. Meter in the owner's unit
- Count **letters**: a draft the user asked for, meaning the first open of a job's letter, or Regenerate. Checks, research and the draft's own paragraph checks are part of that letter and are not counted separately. Keep the money ceilings: GEMINI_MONTHLY_MICRO_USD, and the Cerebras monthly and user-day share.
  - The daily letter limit is an env var (COVER_DAILY_LETTERS). Default 15; the owner decides the number.
- Background modes (prefetch, prewrite, variants, research) yield. They run only while more than half of today's allowance is left, as research already does, and never count as a letter.
- Reopening a job drafted today serves the stored draft, so no model call happens.
- Live rewrites go through Cerebras (redacted, as now) and are gated only by the Cerebras money share, never by the Gemini letter count.
- No client retries on 429.
- Fix the counter contention, e.g. one transaction per letter rather than per call, or a sharded counter. Contention must not kill a stream.

## C. Steerable at first sight (one design, minimal text)
Build the redesign proposal in cover-steering.md:
- margin handles per paragraph: a length thumb and a warmth/technical pad;
- live re-stream with a word-diff ghost;
- preview on hover from the prewrite cache;
- a larger playhead with a "write on" chip;
- an endings chip per sentence instead of the hidden V and hold;
- a looping ghost hint until the first use.

Split the overloaded 14 px knob so that scrub, rewrite, endings and detach are separate visible controls; dragging back to look must never discard text. Touch must work. Keep the 60 FPS rule: no model call on drag, only on release or click.

## D. Limit and empty state
When letters run out, the letter area shows one centred card: the allowance used, a live countdown to the reset, the last stored draft if any, and "Use own model" and "Write it myself". Before that, Cover shows "N letters left today" once fewer than 5 remain. Never show a blank page with a lone ⊙.

## Ownership and verify
- Lane jobs now also owns services/tailor/** and the api's cover routes (lane mail is retired).
- Verify:
  - `make test-py test-web`, plus the cover tests;
  - Playwright shots in sample mode under .tsf/review/cover-v3/ at 1512 px and 390 px (steer, preview, limit state);
  - a 6x-CPU trace on handle drag.
- The e2e cover counter resets at 00:05Z. Do not delete or edit usage docs.
- Commit on lane/jobs and report a ready line. This goes after gmail-connect.

## C3: dials come from the job, not a fixed list (owner, 14:20Z: "is +warmth +technical +length too hard-coded? what am I tweaking?")
Today warmth, technical and length are fixed prompt bands (cover.py _tone and snap). Replace the three fixed knobs with **content axes** for each job:
- **Where axes come from:**
  - the job's extracted requirements (reqs);
  - the cached company research facts;
  - the CV bullets that evidence them.
  
  Take the 3–5 themes that separate this job most, e.g. "Distributed systems", "Climate mission", "Your PyTorch project". Each axis is an embedding direction (theme vector minus the letter's mean) with a ≤3-word label taken from the requirement or research text itself. No hand lists and no LLM call: use the embedder, which is free.
- **Steering:** moving an axis asks Cerebras to rewrite and lean into that theme using the named evidence, on release only. Then re-embed the changed paragraphs and **measure** the letter's projection on each axis. The PullBar shows the measured position, not just the requested one, so the user sees how much the letter actually moved (a closed loop).
- **Tone and length** stay, folded under a small "Style" control. Tone defaults from the research (startup vs bank), and length is structural.
- Axes for a job are cached alongside its letter.

Acceptance:
- two different jobs show different axes;
- moving an axis moves its measured PullBar in the same direction in at least 80% of sample cases;
- no model call during drag;
- 60 FPS.
