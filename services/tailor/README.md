# tailor (port 8005)

- `POST /parse {tex}`: CV source to bullets and profile fields. TeX is never run.
- `POST /push/tailor`: the `tailor.requests` consumer. It rewrites the bullets that best match a shortlisted job.
- `POST /cover/stream {uid, event_id, dials, prefix}`: a cover note as Server-Sent Events. See Cover notes below.
- `POST /cover/lookahead`, `/cover/links`, `/cover/relevance`, `/cover/realize`: the rail, key phrases, dimension menu and steering checks of the Spaceship-parity Cover. See `parity.py`. `/cover/stream` mode `note` also takes `leads` and `controls`.
- `POST /render {uid, event_id, choices}`: the tailored CV as a PDF. The response headers `X-Pages` and `X-Overflow-Lines` give the page count and overflow.

Environment variables:

| Variable | Default | Purpose |
|---|---|---|
| `GOOGLE_CLOUD_PROJECT` | (none) | Project for Firestore, GCS and Vertex |
| `VERTEX_LOCATION` | `eu` | Vertex endpoint (EU multi-region) |
| `GEMINI_MODEL` | `gemini-3.1-flash-lite` | Model used for every Gemini call |
| `GEMINI_DAILY_CALLS` | `14` | Daily cap on Gemini calls for tailoring and `/parse` |
| `COVER_DAILY_CALLS` | `16` | Separate daily cap for cover notes (deploy sets 40) |
| `GEMINI_MONTHLY_MICRO_USD` | `5000000` | Monthly spend ceiling on every Gemini call, in micro-USD (USD 5, about GBP 4) |
| `GEMINI_STREAM_THINKING` | `MINIMAL` | Thinking level for streamed notes |
| `GEMINI_THINKING` | `LOW` | Thinking level |
| `GEMINI_MAX_OUTPUT_TOKENS` | `4096` | Output cap per call |
| `GCS_BUCKET` | (none) | Bucket holding CVs and job text |
| `AI_STUDIO_KEY` | (none) | Gemini Decisions key (secret `wl-ai-studio-key`). Without it, links and relevance use bge and realize uses Cerebras |
| `DECISIONS_MONTHLY_MICRO_USD` | `500000` | Monthly spend ceiling on Decisions, in micro-USD (USD 0.50) |
| `DECISIONS_USER_DAILY_SHARE` | `0.115` | A user's day, as a share of the monthly ceiling |
| `DECISIONS_MICRO_USD_PER_MTOKEN` | `300000` | Assumed price, USD 0.30 per million tokens, until the real price is known (not measured) |
| `EMBEDDER_URL` | `http://embedder:8001` | Embedder service |
| `LATEX_URL` | `http://latex:8006` | latex service |

## Tailoring a job

1. **Choose bullets.** For each job requirement, take the CV bullet closest to it by embedding. Keep only bullets that are closest for at least one requirement, at most 8 per job. A pasted job has no requirements, so it gets the 8 bullets closest to the job text.
2. **Write the ladder.** One Gemini call writes 4 versions of each chosen bullet. Step 0 is the owner's original; step 1 stays closest to the owner's wording and step 4 uses the most of the job's language. Each version is `{text, why, adds_facts, addresses}`, where `addresses` lists the indexes of the requirements it speaks to.
3. **Check every version.** A version that fails any check is stored as the original text, with its reasons:
   - The truth guard (`tailor/guard`, JR-9a) finds no new numbers, tools or names.
   - The model did not mark the version `adds_facts`.
   - A second Gemini call, the claim check, finds no claim the original lacks.
4. **Keep the length.** latex `/measure` gives the original's line count, which is that bullet's budget. A version over budget is shortened once (one call), then checked again (one call). If it is still over, it is refused.
5. **Before any prompt,** lines in the job text that address the model are dropped and reported in `job_flags`.
6. **Skip repeats.** A request is skipped when a ready tailoring already exists for the same CV hash and job content hash.
7. **Retry or fail.** Errors are retried by Pub/Sub. On the 5th attempt the tailoring is marked `failed`.

## Live rows (tailor v2)

`POST /tailor/steer` rewrites one bullet toward one requirement (`mode: "steer"`) or to about 85% of its length (`mode: "shorten"`) on Cerebras, behind `TAILOR_FAST=1` (deploy sets it; the owner said yes on 2026-12-04). The CV text is redacted (name, email, phone, links, address) before it leaves, and the call goes through `fast.Gate` inside the user's day share of the Cerebras money cap. The local guard runs at once and the claim check runs on Gemini. A draft that passes both is kept in the tailoring's `live` map and `/render` prints it as choice `-1`; anything else is shown but cannot be accepted. A live row never takes a letter. When the fast share is spent the answer is 429 `fast_unavailable` and the editor says the written versions (Gemini) still work. Cost per live row: not measured.

## Cover notes

**Fast drafts (cover v5).** When today's letters (`COVER_DAILY_LETTERS`) are used, `/cover/stream` with `fast: true` writes a first draft on Cerebras through the same outline and plan, redacted, with the local slop check after each sentence. It takes no letter and never falls back to Gemini: a spent fast share is 429 `fast_unavailable`. Its claims are checked on Gemini within `COVER_DAILY_CHECKS`; when those are spent the sentences come back "not checked" and Check now runs them after 00:00. `done` carries `fast_draft: true` (also on the saved letter) and `fast_micro_usd`, the settled Cerebras cost of that draft, which the log line `cover fast draft micro_usd=N` repeats. On the test fixture (3.6 KB prompt; the fake reports 1,000 tokens in and 100 out) that is 1,139 micro-USD per call. The reserved worst case at qwen-3.8-27b prices (0.99 in, 1.49 out per token, bytes counted as tokens) is about 3,600 + 1,400 x 1.49 ≈ 5,600 micro-USD, so the user's day share (345,000) holds at least 61 fast drafts. A live draft's cost: not measured yet.

Gemini streams a note in the owner's voice, built from their CV bullets and the job ad (the posting guard runs on the ad first).

**Dials.** `warmth`, `technical` and `length` each take a value from 0 to 1 and set tone, level of detail and length (80 to 300 words).

**Streaming.** Text is sent ahead of display in chunks of 1 or 2 whole sentences.

**Dial changes.** A dial change is a new stream. The client closes the old one, which stops generation, and sends the text it actually showed as `prefix`. The note then continues from there.

**Claim check.** Each finished paragraph is checked against the bullets and the ad.
- Unsupported sentences are marked with their claims; they are not dropped quietly.
- Results are cached by sentence on the tailoring doc, so a dial change does not pay for them again.
- A sentence that could not be checked (cap spent, model down) is marked `not checked`.

**Events:**
- `chunk {text, para}`
- `check {para, sentences[]}`
- then one of `done {text, dials, checks, model}` or `error {code, message}`

A spent cap returns 429 before any event.

**Cap.** Cover notes get £0.05 a day ($0.0635). The worst call is 8k tokens in and 1024 out, which costs $0.0039, so `COVER_DAILY_CALLS` is 16. A note takes 1 stream plus 1 check per paragraph, about 4 calls.

**Latency.** Measured 2026-12-03 on gemini-3.1-flash-lite via `eu`, thinking MINIMAL, fictional CV, 5 runs:
- First token: 1.12 to 1.65 s (median 1.21 s).
- Whole note with checks: 3.3 to 4.1 s, for 126 to 212 words.

### Draws on (JR-68b)

Each finished cover sentence, and each tailored version, names the CV bullet it is closest to. This uses our embedder (bge-small on `embedder-live`), never Gemini, so it adds no Gemini calls or cost. A cover sentence is embedded on a worker thread and compared with the bullet vectors the api stored at upload (`private/{uid}/bullets.f32`); the stream never waits for it, and the `draws` event goes out at the next chunk. A tailored version reuses the vectors the ladder already computed.

A bullet counts if its cosine is at least 0.67. Measured 2026-12-03 on 18 letter sentences against the fictional `jake.tex` bullets (author's labels): 8 of 10 sentences that restate a bullet light the right one, 0 of 8 generic or invented sentences light any. At 0.62, 9 of 10 light but 1 generic sentence does too. A sentence with no bullet close enough gets a soft warning next to the claim check.

## Model and cost

Gemini runs on Vertex AI only, with no API keys. CV text never goes to the AI Studio free tier.

The endpoint is the `eu` multi-region (aiplatform.eu.rep.googleapis.com). Google states that this keeps processing of the data inside the EU. Gemini 3.x models are not served from single regions such as europe-west1 (404 there, tested 2026-12-03). The `global` endpoint makes no residency promise, so CV text never goes there.

The model is `gemini-3.1-flash-lite`, released 2026-05-07, with retirement listed as "May 7, 2027 or later". Recheck the [model versions page](https://cloud.google.com/vertex-ai/generative-ai/docs/learn/model-versions) before that date. `gemini-2.5-flash`, the earlier choice, retired on 2026-10-20.

Prices below are per 1M tokens, from the [Vertex pricing page](https://cloud.google.com/vertex-ai/generative-ai/pricing), read 2026-12-03. They are non-global rates (europe-west1). Thinking tokens bill as output.

| Model | Input | Output | Typical job | Worst job |
|---|---|---|---|---|
| gemini-3.1-flash-lite | $0.275 | $1.65 | $0.0060 | $0.0078 |
| gemini-3.5-flash-lite | $0.33 | $2.75 | $0.0092 | $0.0120 |
| gemini-3.8-flash (intro to 2026-12-31, global rate) | $0.75 | $3.75 | $0.0143 | $0.0187 |
| gemini-3.8-flash (from 2027-01-01, global rate) | $1.50 | $7.50 | $0.0285 | $0.0375 |
| gemini-3.5-flash | $1.65 | $9.90 | $0.0358 | $0.0469 |

The token counts behind the per-job columns:

- **Typical job:** 2 calls, ladder plus claim check, about 5.5k input and 2.7k output tokens.
- **Worst job:** 4 calls, adding shorten and re-check, about 8k input and 3.4k output tokens.

These are estimates from measured prompt sizes for 8 bullets and a 6000-character ad, at about 4 characters per token.

**Measured 2026-12-03** (live test, fictional CV, 3 bullets, `eu` endpoint):

- Ladder: 670 tokens in, 1,003 out (thinking included).
- Claim check: 1,014 in, 551 out.
- Total: 1,684 in and 1,554 out, which is $0.0030.

Output is what costs, and it grows with the bullet count. Scaled to 8 bullets, a job is about 3.5k in and 4.1k out, so $0.0078, which matches the worst-case row. The largest single call, an 8-bullet ladder, comes to about 2.7k output tokens, under the 4096 cap.

**Three candidates per step (JR-68c), measured 2026-12-03** (same live test, fictional CV, 3 bullets, `eu` endpoint, `gemini-3.1-flash-lite`):

| | Calls | Tokens in | Tokens out | USD per job |
|---|---|---|---|---|
| Before (1 version per step) | 2 | 1,549 | 1,435 | $0.0028 |
| After (3 candidates per step) | 2 | 2,846 | 3,751 | $0.0070 |

That is 2.50x per job. Of 36 candidates written, 28 reached the claim check and 27 passed it (96%); 27 of 36 passed every check and are offered. To keep every reply under the 4096-token cap (and so the daily worst case below true), the ladder is written 3 bullets per call and claim checks and shortening go 40 pairs per call: an 8-bullet job is 3 ladder calls and up to 3 claim calls instead of 1 and 1, not measured live.

### The daily cap

The rule is that a full day at the cap costs at most £0.10, which is about £3 a month. £0.10 is about $0.127 (at an assumed $1.27 per £).

The worst single call is 8k input tokens plus the 4096-token output cap, which costs $0.0090. So:

- The cap is 14 calls a day ($0.126).
- That covers 3 to 7 tailored jobs a day, plus CV uploads (one call each).
- `/parse` counts against the same cap. When the cap is spent, `/parse` falls back to fields from the source alone, and tailorings fail with `reason: budget`.

### The monthly ceiling

Every Gemini call (tailoring, `/parse`, cover notes) also counts against one monthly ceiling of `GEMINI_MONTHLY_MICRO_USD`, USD 5 (about GBP 4) by default. The daily caps alone allow more than that (cover notes at 40 a day can reach about $4.70 a month on their own).

- Before a call, one Firestore transaction counts the daily call and reserves the call's worst case on `usage/gemini_month_{YYYY-MM}.micro_usd`. The worst case is the prompt, system text and schema in UTF-8 bytes as input tokens (a token is at least a byte) plus the output cap. If the total would pass the ceiling the call is refused: tailorings fail with `reason: budget`, `/cover/stream` returns 429 `budget_exhausted`, `/parse` falls back to source fields.
- After the call the reservation is settled to the actual cost from the response's usage metadata (thinking billed as output). Settling is keyed by a call id, so a retried settle adds nothing. A call that errors, or a stream closed before its usage arrived, keeps the worst case.
- Prices live in `llm.PRICES` next to the default model, as micro-USD per token (the same number as USD per 1M tokens). A model missing from it is refused, so changing `GEMINI_MODEL` needs a price first.
- A new month is a new document, so the ceiling resets at 00:00 UTC on the 1st.

### Live check

The opt-in live test sends only the fictional fixture to Vertex:

```
WAVELENGTH_LIVE_GEMINI=1 GOOGLE_CLOUD_PROJECT=... uv run pytest -q -m live -s
```

It prints the model, the token use per call and how many versions passed the checks.

It also runs the claim check on the steering-spike rows (`tailor/guard/testdata`):

- The 15 claim-only fabrications that the mechanical guard cannot see must all fail. On 2026-12-03 all 15 failed (15/15 caught).
- All 86 faithful rewrites passed.
- 11 of 12 ladder versions passed every check.
