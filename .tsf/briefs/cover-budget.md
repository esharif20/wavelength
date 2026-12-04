# Cover: get the most out of a small Cerebras budget (lane mail, t1g6)

Owner aim: cheap, but the user feels Cerebras speed wherever it matters, and the UI stays intuitive and wordless.

1. MEASURE FIRST (after run 47240278913 deploys tailor with CEREBRAS env, ~01:50Z):
   - On the first live Cerebras response, log/record the rate-limit headers
     (x-ratelimit-limit/remaining for requests and tokens, per minute and per day).
     Write the real limits + one timed live rewrite (provider=cerebras, first token ms, total ms) to .tsf/review/cover-budget/limits.md.
   - Make the gate follow those headers (remaining + reset), not the CEREBRAS_RPM constant; the constant stays only as a fallback ceiling.
2. FEWER, BIGGER CALLS (if requests bind, not tokens):
   - One call returns several knob stops (e.g. the letter tail at the 2-3 nearest snapped bands), like variants already does; a drag between stops is then a local crossfade, zero calls.
   - Server-side cache keyed by (note id, snapped knob state, prompt hash), short TTL, per user; a revisit is free.
3. STRICT PRIORITY in the gate: knob release / sentence rewrite > scrubber > prefetch. Confirm prefetch goes through spare() like variants; idle prefetch only spends leftover quota.
4. FAIRNESS: caps per user as well as global (one invited user must not drain the 200/day for everyone).
5. UI: no text. When a stop is cached/instant vs fetching vs on the slower fallback, show it by motion/colour of the existing playhead or HUD only. 60 FPS trace rule from plan.md applies.
Tests: unit tests for header-driven gate, priority, per-user cap, cache hit. Ready line with measured limits and trace numbers.
Do not push before run 47240278913 has STARTED (pushes cancel the pending dispatch).

## UPDATE 01:15Z: real limits (owner's Cerebras console, qwen-3.8-27b)
Requests 450/min, 648,000/day; total tokens 750k/min; UNCACHED tokens 150k/min. Console notes limits may be enforced per second (~7/s).
Measured spend: 9 calls, 19.4K tokens = $0.02 (~$1 per 1M tokens, ~$0.002 per call). Balance $4.98, prepaid, no auto-recharge.
So RATE IS NOT THE LIMIT; DOLLARS ARE. Change the design:
- CEREBRAS_RPM 5 -> 60 default (gate still follows headers; per-second smoothing ~5/s). Prefetch and future knobs may use Cerebras freely within the $ cap.
- The binding guard is the USD/month cap (keep USD 1 until the owner says otherwise) + per-user daily share of it. Count cost from response usage (prompt/completion tokens), not call counts.
- Keep the system prompt + redacted CV + job ad as a byte-stable PREFIX so Cerebras prompt caching hits (cached tokens are cheaper and outside the 150k uncached limit); vary only the tail.
- Step 2 (several stops per call) and step 3 (priority) still apply but for cost, not rate.

## UPDATE 01:25Z: owner budget
Owner guide: about 30 cover letters a month is the upper bound. At ~$0.07 a letter (~30 calls) that is ~$2.10.
Set FAST_MONTHLY_MICRO_USD to 2,200,000 (USD 2.20). Size the per-user daily share so one user can do ~3 letters a day (~$0.25/day) without starving others. FAST_DAILY_CALLS is replaced by the cost-based share (or raised to match it).
Add to limits.md the measured cost per letter session (from usage tokens) so we can check the $0.07 estimate.

## UPDATE 01:35Z: the fallback must feel near real-time too
Owner: the Gemini fallback must not be laggy like before. MEASURE before fixing. Split one warm and one cold fallback rewrite into hops:
  request arrival -> provider call (auth, cap reads, redaction, research load) | provider first token | first token -> first byte out
  (does the claim check hold the stream?) | first byte -> first painted word in the browser | any time spent on Cerebras before falling back.
Then fix the slow hop:
- cold start: fire a no-op warm-up when the Cover tab opens (min-instances costs money: owner's call, ask me).
- pre-call: cap counters in memory, write behind; reuse the client/connection.
- model: thinking off/minimal on the Gemini call, cap output tokens, rewrite only text after the playhead; stable prefix (implicit caching).
- failover: when the $ cap is spent, skip Cerebras outright; a Cerebras error gets a short timeout (no long hang before Gemini).
- post-call: if the claim check blocks the stream, emit words first and mark claims after.
- browser: check that no Hosting rewrite buffers the stream.
Make the wait invisible whatever the provider: cache and pre-written stops keyed independent of provider so they serve on fallback; on release the old text stays and new words tick in (never blank, never a spinner); Gemini pre-writing counted against the Gemini monthly cap.
Rules: Vertex EU only, never global, no third provider.
Acceptance: per-hop numbers before/after in the ready line + 60 FPS trace.
