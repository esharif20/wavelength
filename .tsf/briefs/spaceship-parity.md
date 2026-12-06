# Cover = Spaceship, exactly (release 1 of 2; owner 2026-12-06)

The owner wants Cover to behave exactly like upstream Spaceship (chuanqisun/spaceship, MIT, credited in web/NOTICE) as a baseline. Improvements come later in a separate release, so build **no extras** here.

## Read these first
- `.tsf/research/spaceship-parity.md`. The audit: a module table, gesture diffs, the cost table, and the build list in §7. Build that list, in that order, with the overrides below.
- `.tsf/research/spaceship-video.md`. What the demo video shows. Frames are local only, under the scratchpad path given there; never commit them.
- The upstream source, read-only: `/private/tmp/claude-501/-Users-eshansharif-dev-projects-proximity-sensor/01d1f548-abd3-45b1-879b-530d023a4fde/scratchpad/up/spaceship/src/text/`. Port the modules (MIT), keeping their constants, timings and visuals. Don't redesign them.
- `web/qa/spaceship-up.mjs`. The audit's Playwright run of the 5 gestures on upstream. The acceptance run replays the same steps on ours.

## Overrides to the audit (Lead decisions)
1. **Gemini Decisions is allowed now.** The owner OK'd it on 2026-12-06. The key is in Secret Manager as `wl-ai-studio-key`, and the wl-tailor service account can read it. As upstream does, use `POST https://generativelanguage.googleapis.com/v1beta/decisions` with model `gemini-decision-1` and header `x-goog-api-key`. A live test took 240 ms, and question types `noul` and `score` work.
   - **Influence (rail):** a Decisions `score` per sentence, 0 to 3.
   - **Keyword relevance:** a Decisions `score`.
   - **Realisation:** a Decisions `noul`, pinned at ≥0.8 as upstream.
   - **Server-side only.** The key never reaches the browser.
   - **Redact** name, email, phone and links as `fast.redact` does.
   - **Fallback** when Decisions errors or its cap is hit: bge for influence and relevance, Cerebras `realize` for realisation. A fallback never shows an error.
   - **Meter** Decisions tokens (`usage.total_tokens`) under a new `DECISIONS_MONTHLY_MICRO_USD` (default 500000), priced at an assumed $0.30 per million tokens until the real price is known, with a per-user day share like `FAST_USER_DAILY_SHARE`.
2. **Dimensions.** Use upstream's mechanism: the model picks 5 dimensions, most consequential first, with live-generated options where upstream generates them (focus). The 9 story axes are swapped for a letter catalogue of 9: tone, warmth, confidence, specificity, pace, formality, focus (employers and projects from the CV), emphasis (the job's themes), enthusiasm. Merge the attend and dimension calls into one `lookahead` Cerebras call (audit §5).
3. **Cost fixes from audit §5 go in.** Settle aborted streams on an estimate. Spokes and endings become on-demand. Batch realisation. Merge lookahead. Target: one scripted 5-minute session costs ≤8p of Cerebras.
4. **Keep:** claim checks, draft guards, letter metering, the lock floor, keyboard paths, no client retry on 429, and 60 FPS at 6x CPU (imperative DOM, CSS Highlight API, SVG; React sees counts only).
5. **Sample mode** gets sim sources for lookahead, links and realize (random, like upstream's `simulated-*`). Use fictional data only.

## Lanes and the contract
**Lane psrv: server (Sonnet)**
- Owns: `services/tailor/**` and `deploy/services.sh` (wire `wl-ai-studio-key` as env `AI_STUDIO_KEY` with `--set-secrets`, following the CEREBRAS_API_KEY pattern at line 130).
- Items: audit §7 #1, #3, the server halves of #4, #5 and #7, and #8 metering.

**Lane pweb: web (Opus)**
- Owns: `web/src/lib/spaceship/**`, `web/src/components/cover/**`, `web/src/lib/coveraxes.ts`, `web/qa/**`, `web/src/test/*cover*` and `*spaceship*`, and `web/NOTICE`.
- Items: audit §7 #2, #4, #5, #6, the web half of #7, and #8 Playwright.
- Build against the contract with the mock until psrv lands.

**Contract.** All routes take `uid` and `event_id` like `/cover/check`. Errors use the existing `error(code, kind, msg)` shape.
- `POST /cover/stream` with mode `note` adds two fields:
  - `leads: [{phrase: str ≤200, keyword: str ≤40}]`, at most 5;
  - `controls: [{dimension: str ≤32, value: str ≤32, strength: "slight"|"moderate"|"strong"}]`, at most 3.

  These are rendered as upstream's KEY PHRASES and CONTROLS blocks after the job and CV bytes.
- `POST /cover/lookahead {text, taken: [str]}` returns `{phrases: ["...[kw]..."] ≤3, dims: [{name, options: [str] 2..5}] ≤5}`. It is one Cerebras call, redacted, temperature 0.3, metered on the Cerebras share, and cached by (text hash, taken).
- `POST /cover/links {text, focus: {kind: "tip"|"box", text}}` returns `{scores: [{i: int, s: float 0..1}]}`, one per sentence before the focus, at most 20. It uses Decisions `score`, with bge cosine as the fallback, and is cached by key.
- `POST /cover/relevance {text, tip, leads: [str]}` returns `{scores: [float 0..1]}`. It uses Decisions, with bge as the fallback.
- `POST /cover/realize {controls: [...], sentences: [{i, text}]}` returns `{hits: [{control: int, i: int, p: float}]}`. It is one batched call (Decisions `noul` per control × sentence), with Cerebras as the fallback.

## Done (the release gate)
- Replay `web/qa/spaceship-up.mjs` steps 1 to 5 on ours in sample mode. Shots go to `.tsf/review/spaceship-parity/final-*.png` beside `up-*.png`, and each gesture must behave like upstream:
  1. a scrub regenerates;
  2. the rail lights;
  3. boxes link to the knob and steer;
  4. the vector fan works with direction and strength, and vectors park;
  5. three vectors give margin pins with percentages.
- `make test-py test-web` passes.
- In the 6x-CPU trace during a scrub, p95 frame ≤16.7 ms.
- The cost tally for one scripted session is ≤8p Cerebras. Decisions tokens are logged.
