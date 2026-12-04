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

## C2+C3 (one section, supersedes the C3 draft and the hc C2 notes): the letter steers on axes from the job
Owner (14:20Z): "is +warmth +technical +length too hard-coded? what am I tweaking?" Upstream Spaceship has no vectors either: its knobs are prompt words, chosen from a fixed catalogue of 9 axes, and a judge model checks each sentence afterwards (.tsf/research/spaceship.md). We go past it on choosing the axes and on measuring them.

**0. Signal check first (offline, sample letter).** Does a steered rewrite move its projection on the axis more than a no-op rewrite does? Confirm which embedder the cover path calls (the embedder 429'd today). If there's no signal, stop and report.

**Axes.**
- **Source:** the job's requirements (reqs), the cached research facts, and the CV bullets.
- **Choice:** 3–5 per job, ranked by **headroom**: the job's emphasis on the theme minus the letter's current projection.
- **Evidence gate:** an axis is offered only where a CV bullet clears a similarity floor. A theme with no evidence shows as a greyed "gap", never as a dial, so steering can't push toward invented claims.
- **Fixed origin:** centre once per job, as core.BulletDials does. Never subtract the moving letter mean, so a bar can't shift under the user.
- **Labels:** ≤3 words taken from the requirement or research text. If research.find can return themes in its existing schema, use that, with no extra call.
- **Stability:** the set stays fixed per job and re-ranks only on settle.
- **Cache:** axes are cached with the letter. snap() bands per axis keep the Cerebras prompt cache hitting.

**Steering.**
- On release only: Cerebras rewrites to lean into the theme using the named evidence.
- Then re-embed the changed paragraphs and measure.
- The axis PullBar shows the **measured** position next to the requested one.
- The pre-steer text is the unsteered twin: underline flipped words (worddiff.ts) beside the bar's delta.
- Claim checks run as in B. Refused rewrites show as a ghost with a reason.

**Style.** Tone and length fold under one small Style control. Tone defaults from research (startup vs bank).

**Handles.** Margin handles per paragraph act on the same axes. Hover preview comes **only for the top-ranked axis** from prewrite, never all axes in both directions.

**Cost.** Write the Cerebras calls per letter into cover-spend.md, with a typical session of 6 steers. At about $0.00225 a call, the $1 cap is roughly 440 calls a month. If a typical letter costs more than 15 calls, report before building the previews.

**Sample mode** gets canned axes, so shots and tests run without a model.

**Acceptance.**
- Two jobs show different axes.
- A steer moves the measured bar in the requested direction in at least 80% of sample cases.
- The **claim-check pass rate doesn't drop** against the current dials.
- No model call during a drag.
- 60 FPS at 6x CPU.
