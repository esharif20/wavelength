# Review: b241af6 (Cover v3 B: meter the day in letters)

Scope: the money and correctness questions in cover-v3.md sections A and B and .tsf/research/cover-spend.md. Line numbers are at b241af6. Only defects are listed.

## Standards

The repo has no CODING_STANDARDS, CONTRIBUTING or similar standards file, so nothing was checked against documented rules. No hard violations. Baseline smells are left out because this review lists defects only.

## Spec

### 1. One open can count two letters and write none (high)
- services/tailor/cover.py:680: `_take_letter(note)` counts the letter before `research.find` (691) and before `_write` takes the first model piece (481).
  - If `_write` then raises, the letter stays counted and nothing is written. The raise can be an LLMError or model down (502), a CounterBusy from `reserve` (502), or MonthlyBudgetExceeded (429).
  - Nothing gives the letter back.
- web/src/components/cover/SpaceshipWriter.tsx:199: `fresh = !prefix && (passes.current > 0 || !!initial)`.
  - web/src/lib/spaceship/writer.ts:524 retries a non-final error once, because MAX_FAILURES is 2.
  - That retry is a pass from nothing with `passes.current` at 1, so it is sent as `fresh` and the tailor calls `take_letter` again.
  - Even without `fresh` it would count again, because no letter was stored.
- Failing case: the owner opens a job with no saved letter and Gemini answers 502 on the first piece. That costs 2 letters and 2 reserved Gemini streams, and shows no draft.
- Spec B says a letter is "a draft the user asked for": one open, and a retry the client started on its own. Possible fixes:
  - count the letter only once the first piece has arrived, or refund it when `_write` raises;
  - don't mark the writer's own retry as `fresh`.
- The same root cause applies when a draft is aborted.
  - services/api/internal/core/cover.go stores only on `done`.
  - So a first draft that is closed, cut by a timeout, or ended by an error before `done` leaves nothing stored, and the next open counts another letter.
  - cover-spend §6 asked that "a crashed stream still stores what was written". The diff does not do that.

### 2. Variants still spend Gemini when half or fewer of the letters are left (medium)
- services/tailor/cover.py:654: `checks = note.check([head + t for t in out]) if out else []` has no gate.
- The diff gates only the Gemini variants stream (`elif _spare(note)`). When Cerebras writes the endings, the Gemini claim check (one `cover_llm.json`) still runs whatever letters are left.
- Failing case: 2 of 15 letters are left and the owner scrubs endings. Every hold spends 1 Gemini call.
- Spec B: "Background modes (prefetch, prewrite, variants, research) ... run only while more than half of today's allowance is left".

### 3. Research inside a rewrite has no half-left gate (medium)
- services/tailor/cover.py:691: `research.find` runs on every `note` and `prefetch` pass, not only on a letter.
- Outside a letter, `note.d.cover_llm` is the normal Budgeted, and nothing checks `_spare` first.
- A failed search (`_search` returns `error: unavailable` or `budget`) is not cached, so each later steer starts a fresh search-grounded Gemini call. Its worst case includes RESEARCH_MAX_QUERIES searches.
- Failing case: research for the company failed on the draft. With under half the letters left, every steer release runs a new search.
- Spec B says research yields like the other background modes, and cover-spend §1 already flags this.
- This line is unchanged by the diff. Counting research inside a rewrite as "background" is my reading of the spec.

### 4. Prefetch is not gated on the server (low)
- services/tailor/cover.py:464 and 481: mode `prefetch` tries Cerebras, then falls back to `note.d.cover_llm.stream` with no `_spare` check.
- Prefetch is only fired from CoverWriter.tsx (and the sample or mock store), and CoverWriter is no longer mounted: SpaceshipWriter imports only `checkedLine` from it. So the live web cannot reach this today.
- But the api still forwards `mode: "prefetch"`, and the spec rule is enforced only in `_prewrite` and `_variants`.

### 5. One retry loop is left (low)
- web/src/lib/spaceship/writer.ts:510-516: a pass that ends with outcome "done" but adds no words is retried every 1, 2, 4, 8, 16, 16 ... s with no limit.
  - `failures` is counted only on the rejection branch (520-528).
- Every retry is a full pass (Cerebras, or Gemini if Cerebras falls back).
  - From nothing, `passes.current > 0` sends `fresh`, so each retry is a new letter until the letters run out.
- Failing case: the model sends only whitespace, or a rewrite past the knob comes back empty.
  - cover.py:787 always emits `done` with `(note.prefix + written).strip()`. The only exception is an LLMError, which ends in an SSE `error`.
  - The writer then polls for ever.
- This contradicts the commit's "no retry loops", and cover-spend §6: "Do not auto-retry a pass that failed after it opened".

## Checked and fine
- **Monthly ceiling.** Every Gemini path goes through `Budgeted._reserve`, which reserves the month:
  - the stream, json and research calls, both inside a letter (where `day_key=None` skips only the day count) and outside one;
  - the research route and settle checks.
  - In production, `cover_llm` is always a `deps.Budgeted` (app.py:60).
  - No path I read reaches Gemini without GEMINI_MONTHLY_MICRO_USD.
- **Contention retry.** `reserve` and `take_letter` try again only on ABORTED or contention, which means Firestore did not commit. A retry under the same `call_id` cannot charge twice.
  - Other errors, including the firestore "Failed to commit in N attempts" ValueError, become CounterBusy at once.
  - Paragraph checks catch it as "not checked".
- **429 mapping.** It is correct. The tailor's `error()` puts `code` at the top level, which is where tailor.go reads it:
  - tailor `letters` → Go ErrLetters, checked before ErrBudget → api code `letters` with status 429;
  - web `isCap` and `capLine` treat it as final;
  - `budget` and `budget_exhausted` still map as before.
- **Serving the stored letter.** It is safe on job and money:
  - `note.saved` comes from this uid and event's tailoring doc;
  - no model call and no `take_letter` on that path;
  - the api skips storing when `served` is set.
  - It does not compare dials. That is harmless here, because the web keeps its own dials and the served `done` is not stored.
- **Prewrite and the /cover/research route** check `_spare` or `letters_left`. A failed read counts as spent, so the check fails closed.
