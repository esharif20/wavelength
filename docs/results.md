# Results

Measured numbers only. Anything not measured says so.

## Local end to end

`make e2e` (`deploy/local/e2e.sh`, lane go) brings up the Docker Compose stack (Pub/Sub, Firestore and GCS emulators, embedder, router, 3 matchers, api, ingest), loads a fixture index, publishes 3 Events and checks that every expected Match and Delivery arrives. It then stops matcher-1 and checks again. Result: passed; no Delivery was lost before or after matcher-1 stopped. Latency was not measured in this run.

## Semantic routing

Offline, on 3,000 synthetic subscriptions (lab/synthetic.py) in P = 16 semantic partitions (lab/partitions.py), compared with exact brute-force matching (lab/metrics.py). Measured by the ml lane's lab tooling; numbers reported to the Lead, raw output not yet committed under lab/out/results.

| Mode | Partitions queried | Recall vs exact | Events missing at least one match |
|---|---|---|---|
| nearest-k, k = 1 | 1 of 16 (6.25%) | 56.8% | not reported |
| nearest-k, k = 2 | 2 of 16 (12.5%) | 75.3% | 94.1% |
| nearest-k, k = 4 | 4 of 16 (25%) | 88.3% | not reported |
| bounded (lossless) | all 16 (skips 0%) | 100% | 0% |

An earlier independent check (`.tsf/research/pruning-check.md`: 3,000 template subscriptions, 1,350 real arXiv and HN Events, 2% median match rate) found the same shape: bounded pruning skipped 0.0% of partitions at every P from 4 to 32, and nearest-k at k = 2 of 16 recovered 70.8% of matches with 94.6% of Events missing at least one. The two differ in subscription set and match rate, so their recall figures are not interchangeable.

Not measured yet: recall vs fan-out from Lab runs on the deployed system (GH-21).

## Briefing speed

Measured 2026-12-02 on Apple M1 Pro, by `services/briefing/spike.py --tokens 100 --runtime both` (greedy decode, 100 new tokens, batch 1, 5 runs each, median reported; tok/s counts tokens 2..n over the time after the first token, so prefill is excluded).
Model Qwen2.5-1.5B-Instruct; steering hook on decoder layer 17 of 28.
1-minute load average at the start of the run: 71.2 on 8 cores (other work on the machine slows MPS decode; compare runs only at similar load).

| Runtime | No hook tok/s | Hook adding a delta tok/s | Model load s |
|---|---|---|---|
| PyTorch 2.15.0 on mps, float16 | 24.9 (runs: 30.7, 30.5, 24.9, 7.6, 22.0) | 24.6 (runs: 25.9, 25.5, 17.7, 21.1, 24.6) | 13.6 |
| MLX (mlx-lm), Qwen2.5-1.5B-Instruct-4bit | 75.7 (runs: 75.7, 87.2, 73.7, 85.1, 61.8) | 64.2 (runs: 63.9, 71.3, 61.4, 64.2, 72.1) | 2.1 |

Decision: PyTorch on MPS decodes at 24.6 tok/s with the hook, at or above the 20 tok/s bar, so the service keeps one PyTorch code path for MPS (local) and CUDA (L4).

Time to first token (PyTorch, prompt of the spike): 130 ms.

Mid-stream weight change: the delta is off for tokens 0..49 and on from token 50 (a crude 'ocean' direction, mean difference of 6 vs 6 sentences, norm 0.8 x the layer's median residual norm = 51.7).
PyTorch: first token that differs from the unsteered greedy run is token 54 (the prefix is identical, so the change starts at the switch).
MLX: first differing token is 52; mlx-lm computes one token ahead, so a change lands one token after it is set.

PyTorch text, unsteered: '**Briefing: Three New Papers on Efficient Transformer Inference**\n\n**Objective:**\nTo provide an overview of three recent papers that focus on improving the efficiency of transformer-based models for inference, which is crucial for real-time applications and resource-constrained environments.\n\n**Key Points:**\n\n1. **Title:** "Efficient Transformer Inference via Low-Rank Approximation"\n   - **Authors'

PyTorch text, steering on from token 50 (after the switch): '.\n\n**Key Points of the Briefing**\n\n1. **Introduction to the Transformers and their Environments**\n   - The vast expanses of the oceans and the vast expanses of the continents, the vast expanses of the icebergs, the'

## Briefing steering directions

Built 2026-12-02 by `python -m briefing.directions` on Apple M1 Pro (MPS, fp16, 1409 s under heavy machine load), from the ml lane's draft `concepts/curated.json` (8 Concepts, 14 positives and 14 negatives each). Full evidence, including sample texts per strength: `services/briefing/briefing/data/act.qwen2.5-1.5b.json`.

Method: mean difference of layer outputs over positives vs negatives, each in two chat templates (token 0 excluded). Layer sweep at layers 8, 11, 14, 17, 20 of 28: for each Concept, steer greedy generation (48 tokens, 2 fixture prompts, both signs) up a ladder of strengths (0.15 to 0.6 of the layer's median residual norm) until incoherent, and score the best coherent shift as (E(text+) − E(text−))·d_embed with bge-small. Coherent means prompt-conditioned perplexity under the unsteered model ≤ 7.0× the unsteered text's and distinct-bigram ratio ≥ 0.5; the 7× gate was set by reading a full ladder (fluent at 5.4×, broken at 10.6×).

Layer sweep, mean best shift: L8 0.213 · L11 0.212 · L14 0.245 · L17 0.255 · L20 0.241. Chosen: layer 17 (median residual norm 62.2).

Directions were orthogonalised (Gram-Schmidt, curated order). Largest raw overlaps: practical·systems 0.55, systems·frontier −0.45, practical·frontier −0.42, beginner·substance −0.43.

| Concept | Max strength (× residual norm) | Delta norm at full weight | bge shift at max | Max perplexity ratio at max | Cosine with raw direction after orthogonalisation |
|---|---|---|---|---|---|
| practical | 0.35 | 21.8 | 0.257 | 3.4 | 1.00 |
| systems | 0.35 | 21.8 | 0.257 | 2.6 | 0.84 |
| beginner | 0.5 | 31.1 | 0.134 | 5.7 | 0.93 |
| substance | 0.5 | 31.1 | 0.296 | 4.4 | 0.89 |
| open_code | 0.35 | 21.8 | 0.145 | 1.8 | 0.88 |
| efficiency | 0.5 | 31.1 | 0.278 | 4.8 | 0.90 |
| security | 0.5 | 31.1 | 0.364 | 3.0 | 0.91 |
| frontier | 0.5 | 31.1 | 0.415 | 5.2 | 0.84 |

Total delta norm is capped at 31.1 (the largest single maximum). All 8 Concepts at full weight under that cap stayed coherent on both prompts (perplexity ratios 3.0, 1.7).

End to end (`try_ws.py`, real service, sampling at temperature 0.7, top-p 0.9, repetition penalty 1.1, same loaded machine): weights sent after token 40 applied at token 42 in both runs; decode 18.0 and 17.2 tok/s; the GPU guard's counter went from 600 s to 586.3 s for a 13.7 s stream. With security at +0.6 the text began calling the fixture items "vulnerabilities": steering changes framing and also invents claims, so the UI should label the Briefing as steered generation, not a factual summary.

Not measured yet: the same on a Cloud Run L4; calibration against human judgement.

## Steering vs LLM query rewriting

Not established. The plan was nDCG@10 and precision@10 for unsteered, steered and LLM-rewritten queries on
3 narrow subscriptions, graded by a local LLM judge (qwen3.5:4b) with blind pooled judging. A blind second
judge (Claude Opus 5.5) then graded 30 random judged items (`lab/labels/claude-spotcheck.jsonl`):

| | grade 2 | grade 1 | grade 0 |
|---|---|---|---|
| local judge | 27 | 0 | 3 |
| second judge | 2 | 10 | 18 |

Exact agreement was 4 of 30 and relevant-vs-not agreement 13 of 30; the local judge rated papers on robot
reward models and neural tangent kernels fully relevant to MoE and KV-cache interests. A judge that says
"relevant" to nearly everything cannot separate the three rankings, so the table it produced is not claimed.
Next step: a human-labelled set of about 50 items per subscription, or a larger judge validated the same way.

## Job Radar calibration

Measured 2026-12-03 by the jobs lane: the owner's real CV (private, not in the repo) against 511 live UK tech postings. Aggregates only; no CV text and no job titles are published here.

| Question | Result |
|---|---|
| Bullet-mean score, CV against the 511 jobs | median 0.674, 90th percentile 0.721 |
| Default profile bar | 0.69, set from those two numbers |
| Seniority of the top 50 | 58% had senior titles, so `seniority_max` from the parsed CV is on by default |
| Non-engineering titles among the "tech-looking" ones | 14-20% were mechanical, civil, sales or support roles, so the field tag drops `non_tech` and `other_engineering` by default |

One CV and one day of postings: the numbers show the scale of scores, not how well ranking works. Whether the top of the inbox is what the owner would apply to has not been measured.

## Steering spike: a job lens on the 1.5B model

Run 2026-12-02 (`.tsf/research/steering-spike.md`, data in `.tsf/research/steering-spike/`). Question: does activation steering tailor CV bullets to a job better than a plain prompt? Qwen2.5-1.5B-Instruct, a 10-bullet synthetic CV, 3 job ads, 8 conditions, 220 generations, graded blind on relevance, fidelity and fluency (1-5).

Verdict: **no**. The rule set before unblinding was that steering must beat the neutral prompt on relevance without losing fidelity, and steering plus prompt must beat the prompt alone. Neither held.

| Condition | Relevance | Fidelity | Serious fabrications (fidelity ≤ 2) |
|---|---|---|---|
| Neutral prompt | 2.90 | 4.70 | 0 of 30 |
| Tailoring prompt | 2.87 | 3.57 | 9 of 30 |
| Job lens at 0.35 | 2.87 | 4.67 | 0 of 30 |
| Job lens at 0.5 | 2.57 | 3.60 | 5 of 30 |
| Prompt + lens at 0.35 | 2.70 | 3.40 | 7 of 30 |

- The lens at the safe strength changed wording, not relevance: it won 0 of 30 relevance comparisons and added no job-ad words. At 0.5 it lowered all three scores.
- The tone dials were invisible at 0.2. Measured mechanically (not blind graded) at 0.35-0.5, the "quantified" dial worked by inventing numbers (90% of outputs at 0.5) and the "concise" dial made bullets longer.
- Telling the model to tailor lowered fidelity: it invented employers, tools and claims.
- The mechanical truth guard missed 16 of the 41 serious fabrications because they introduced no new name or number, so Job Radar adds a claim check of each rewrite against its source bullet.

Consequence: Job Radar does all language work with a cloud model and uses vectors for matching and measurement only; activation steering stays in the Briefing and the Lab. One model, one small CV, one run, greedy decoding: this says nothing about larger models.

## LLM-judge failure

Two places a small local judge was tried and failed validation:

- The steering-versus-query-rewriting comparison (see [above](#steering-vs-llm-query-rewriting)): the local judge agreed with a second judge on 4 of 30 exact grades, so that table is not claimed.
- Job-ad cleaning and tailoring prompts are therefore not judged by a local model; the truth guard and claim check run on every rewrite, and the guard's own behaviour is tested against the spike's fabrication examples.

## Tick CPU

Measured on Cloud Run (2026-12-03), first full pass of the 81 seeded boards: 4 ticks from 02:00 to 02:45, 254 + 248 + 243 + 33 s of tick time (each inside the 4-minute budget), 80 boards polled plus 1 transient error, 12,205 jobs published (after 8,002 from Workable and HN). No OOM; the tick lease was released after every tick; matches.dlq and tailor.dlq stayed at 0. The embedder drained the backlog at about 190 events a minute (2 instances x concurrency 4). Later ticks fetch only changed boards, so the 15-minute interval stays.

## Not measured yet

- Tick CPU on the seeded sources (above).
- Cold `/search` over the 12k backfill objects; if over 2 s, per-day vector packs are added first (JR-20b). This blocks the cloud deploy of Job Radar.
- Streamed first-token latency and cost of Gemini on Vertex for tailoring and cover notes.
- End-to-end time from a posting appearing to its delivery on the deployed system (the mock build's "3.7 s" is sample data).
- Whether the tailored bullets are accepted in practice.
