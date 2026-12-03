# Real-time AI ("AI at the speed of interaction") for Wavelength, going into 2027 (researched 2026-12-03)

Tags: [V] = I opened the source on 2026-12-03 (link given). [E] = estimate, inference, or a headline I did not open.
"cerebras.md" / "cerebras-bakeoff.md" = sibling files in this folder (verified or measured the same day).
Method: HN Algolia (stories since 2026-08-01), GitHub search (`created:>2026-08-01`, by stars), then opened primary pages with curl.
Coverage gaps: X/Twitter, Instagram, the Vercel and Cerebras showcase galleries and Artificial Analysis are JS or login-walled, so I did not read them. Spaceship's reach
(1179 stars against a 9-point Show HN) suggests most of this scene lives on X, which I could not see [E].

## 0. Headline findings
- Real analogues are scarce. Searching GitHub and HN since Aug 2026 turned up almost no other live-steered writing UIs besides spaceship. Most activity is in
  (a) streaming generative UI and (b) a new class of non-generative "decision models" that answer in about 30-250 ms [V, pages below]. My reading is that (b) is the biggest Aug-Dec 2026 shift [E].
- Spaceship itself uses one: Cerebras gpt-oss-120b for text (author: "~200ms latency") plus the **Gemini Decision API** ("~150ms") for focus detection and evaluation. [V] https://hn.algolia.com/api/v1/items/50519664
- The owner's own numbers set the floor. From the Mac, Cerebras time to first token is ~0.42 s and a whole letter takes ~0.8 s; Flash-Lite EU takes 2.66 s [V cerebras-bakeoff.md].
  The owner's TTFT is double the author's 200 ms. My guess is that UK-to-US round trip and time-to-first-token now limit latency, not tok/s [E].
- Wavelength's own steering spike already shows why the truth guard is essential. Prompt-only tailoring ("P") had 7/30 confirmed guard violations; activation steering at 0.35 had 0/30 [V steering-spike/posthoc.json].
  Prompt-driven Cerebras knobs behave like "P", so every knob output needs the guard [E].

## 1. What others built (Aug-Dec 2026)
| Project | What it does | Stack | Why it feels fast | Licence / stars / date |
|---|---|---|---|---|
| chuanqisun/spaceship https://github.com/chuanqisun/spaceship | Focus monitor, attention lock, "future vector steering" knobs, scrub to regenerate alternative futures | Cerebras gpt-oss-120b + Gemini Decision API, browser, user's own keys in localStorage | "aggressive speculative generation" plus cache invalidation; the knob moving backward empties future text and cancels in-flight requests [V README] | MIT, 1179 stars, created 2026-11-16 [V] |
| chuanqisun/orbital-strike | "A cybernetic DJ interface" by the same author (same loop, music) | not read | not read | none, 7 stars, 2026-11-20 [V metadata] |
| firelex/jeff https://github.com/firelex/jeff | Library of "decision functions": unstructured text in, typed `Decision` with calibrated confidence out, abstains when unsure | 0.8B open model, local on Apple silicon/CUDA or hosted API; Python/Node/Rust SDKs | no text generation, one pass; "~30 ms" per HN title [V README; 30 ms is E] | MIT, 1612 stars, 2026-09-28 [V] |
| TypeSafe Jev https://typesafe.ai/blog/introducing-system-one-models-and-jev | First "System One Model": structured, calibrated decisions, "two orders of magnitude faster" than LLMs, "can't hallucinate" (gives up strings) | proprietary API, early access | parallel sampler; RLCD training | 2026-09-15, 1989 HN points [V] |
| Google Stitch "rapid canvas" and Gemini Notebook router | Stitch makes playable wireframes of a product flow "in seconds"; Notebook routes queries with Decisions, "up to 40% lower latency" | Gemini Decisions API | decision in one pass instead of generation [V Gemini blog below] | product features, Nov 2026 |
| thesysdev/openui + OUI-1 https://www.openui.com/blog/oui-1 | Generative UI standard; OUI-1 is a DiffusionGemma 26B-A4B finetune that writes UIs; the earlier "AppLess" demo ran Gemma 4 **on Cerebras** | openui-lang is "up to 67% fewer tokens than JSON and streams"; target is UI generated in under 1 s | streaming DSL instead of JSON; diffusion model | MIT repo, 16.6k stars; weights Apache-2.0; 2026-09-08 [V] |
| MindLab-Research/dsh-generative-ui | Agent writes TSX and "the web UI compiles every frame as it streams" | DeepSeek harness | progressive compile during the stream | Apache-2.0, 215 stars, 2026-08-20 [V description only] |
| wzc520pyfm/open-intelligent-ui | Generative UI with no component catalogue: the model builds pages from a UI SDK plus DESIGN.md | not read | not read | MIT, 253 stars, 2026-11-22 [V description only] |
| Foolscap https://foolscap.works/ | Writing app that "reads as you write", surfaces "facts that don't agree" and loose threads, "never writes a word for you" | not stated | analysis runs alongside the writing, not as a chat | closed, HN 133 pts, 2026-11-19 [V] |
| RollTab (simedw) https://simedw.com/2026/08/20/midi-autocomplete/ | "Copilot for piano": a 125M model continues what you play, on device | custom small model on iOS | on-device; the author shrinks the model "to reduce footprint and latency" | HN 598 pts, 2026-08-20 [V] |
| juw12/kemudi | Steering knobs for a local LM using real activation vectors, each with a measured dose-response | local model | n/a | MIT, 0 stars, 2026-11-17 [V description only] |
| TabbyML/weight-space-playground | In-browser demo: an LLM edited 0.016% of Qwen3.5-0.8B's weights | WebGPU | on-device | none, 1 star, 2026-11-19 [V description only] |
| rushikeshg25/locai | Private on-device browser writing assistant | WebLLM | on-device | none, 2 stars, 2026-11-04 [V description only] |
| Voice-speed (titles only) | KoljaB/RealtimeVAD ("trading false positives for 110ms earlier end-of-speech", 2026-11-12); Sophon-Realtime-4B, an open full-duplex voice model for a 24 GB GPU (2026-11-29) | not opened | earlier end-of-turn detection; full duplex | [E, HN titles only] |
| echohive "What if AI wrote 1M tok/s?" https://www.echohive.ai/one-million-tokens-per-second | Essay: "Drafts would arrive almost instantly. Knowing which one to trust would not." | n/a | n/a | 2026-10-02 [V] |

Takeaway [E]: the people building "speed of interaction" in late 2026 pair a fast generator with a fast judge, and stream structure instead of prose. Spaceship (Cerebras plus Decision), Stitch and Jeff all follow this. Wavelength should adopt the pairing, not just a faster model.

## 2. Inference stack trend into 2027
Fast generators (prices per 1M tokens, in/out):
- Cerebras: gpt-oss-120b $0.35/$0.75 (~3000 tok/s); qwen-3.8-27b $0.99/$1.49 (~1850 tok/s) [cerebras.md, V there]. Developer (pay-as-you-go) limits: gpt-oss-120b 1K RPM and 500K uncached TPM; qwen 300 RPM and 150K TPM; no hourly or daily caps [V] https://inference-docs.cerebras.ai/support/rate-limits.md.
  Speculative look-ahead at 3-5 calls per dwell stays far inside these limits [E]. The free trial is 5 RPM for gpt-oss and is not enough.
- Groq: gpt-oss-20b 1000 tok/s at $0.17/$0.36; gpt-oss-120b 500 tok/s at $0.33/$0.71; 1K RPM; whisper-large-v3-turbo $0.04/hour.
  The Llama models are now "Enterprise / contact sales" [V] https://console.groq.com/docs/models. Groq hardware now ships as "Nvidia Groq 3 LPX" (Aug 2026) [E, HN titles only].
- Inception Mercury 3 (diffusion LLM): 1,068 tok/s on Nvidia GPUs; 1M context; $0.20/$0.70, 50% off at launch to $0.10/$0.35; "on par" with GPT-6 Luna and Claude Haiku 5.5 [V] https://www.inceptionlabs.ai/blog/introducing-mercury-3 (2026-10-19). US provider [E].
- Frontier-fast is getting faster but is gated: GPT-5.6 Sol "Ultrafast" on Cerebras runs up to 750 tok/s, for select customers only [V] https://www.cerebras.ai/blog/accelerating-gpt-5-6-sol-ultrafast-with-openai (2026-08-13).
  Cerebras plans to roll out disaggregated inference "across hundreds of megawatts ... by the end of 2027" [V] https://www.cerebras.ai/blog/cerebras-launches-disaggregated-inference.
  AMD acquired Taalas, whose ChatJimmy demo etches the model into silicon (Aug 2026) [E, HN title].
- Vertex EU: Gemini 3.1 Flash-Lite non-global $0.275 in / $1.65 out [V] https://cloud.google.com/vertex-ai/generative-ai/pricing.
  A second table lists $0.495/$2.97; I assume that is a priority tier [E]. Some models carry a promotional "50% credits back" [V]. Gemini Embedding $0.00015 per 1K tokens ($0.15/M) [V same page].
  Grounding with Google Search: 5,000 grounding queries a month free across Gemini 3/4 models, then $14 per 1,000 [V same page].
- Mistral (EU): Large 4 at $0.5/$1.5 [V] https://mistral.ai/pricing. Mistral Small and Ministral 3 (3B/8B/14B) are listed but I did not read their prices or speeds [V names, docs.mistral.ai models page].
  Mistral is EU-hosted, but it is not on the owner's approved list for CV text [E].
- Not checked: SambaNova, Fireworks, Together (no pages opened).
  Speculative decoding is now routine in serving stacks (vLLM on AMD post, 2026-09-07; "Why is speculative decoding fast?", 2026-10-19) [E, HN titles]. It is the provider's job; Wavelength's "speculation" is UI-level prefetch.
- Small models seen only as headlines: Gemma 4 26B-A4B (Thinking-cap and Maple posts), Qwen3.8-Flash-Next (2026-08-26), Cactus Needle 8-29 MB automation models [E, HN titles].

Fast judges, the new "System One" class:
- Gemini Decision 1 / Decisions API (2026-11-11): scores "up to 1,000 yes/no, choice, and rubric-scoring questions" in one pass, end to end in 150-250 ms, $0.10/M input, **$0 output**.
  Shared input is billed once per request. AI Studio has a no-cost tier [V] https://blog.google/innovation-and-ai/technology/developers-tools/gemini-decisions-api/
- It is not on Vertex yet. The post says "support coming soon to Gemini in Google Cloud", and it is absent from the Vertex pricing page today [V both].
  So for now it is Gemini API (AI Studio) only, which rules it out for CV text. Revisit when it lands on Vertex EU.
  Integrations listed: OpenRouter, Vercel, LiteLLM, LangChain, Pydantic AI, Pipecat, LiveKit [V].
- OpenAI Decisions API went to public beta on 2026-10-06 [E, HN title]. Jeff (open 0.8B, local) is above.

On-device and browser:
- Chrome built-in AI: the **Prompt API ships to web pages in Chrome 148** (extensions since 138). Summarizer, Translator and Language Detector shipped in 138. Writer, Rewriter and Proofreader are still in developer trial [V] https://developer.chrome.com/docs/ai/built-in-apis
- Apple Foundation Models: Swift API, on device plus Private Cloud Compute; macOS 27 adds an `fm` CLI [V] https://developer.apple.com/foundation-models-framework/. A web app cannot call it directly; it would need a local helper [E].
- WebLLM (Apache-2.0, 19.4k stars, pushed 2026-11-20) and transformers.js (Apache-2.0, 16.5k stars, pushed today) are both active [V GitHub API].
- Desert Ant Labs (EU, 2026-09-08): 18 single-task on-device models with a JS SDK, "fast enough to use on every frame or keystroke". Free up to 100k monthly active devices.
  Includes **Redact**, a 12 MB PII detector, reported at 88.8 against GLiNER-PII's 91.1 at 2.3 GB [V] https://desertant.com/blog/introducing-desert-ant-labs/
- A 16 GB Mac rules out OUI-1-size (26B) local models. Stick to models under 1B in a Worker, or Chrome's built-in model [E].

Avoiding churn [E]: Cerebras retired models after 3-9 months [cerebras.md]. The durable layer is the **OpenAI-compatible API shape** plus the **gpt-oss family**, which both Cerebras and Groq host [V both pages], so one config switch fails over.
Keep model IDs in config, and run a 10-case regression (the bake-off harness) whenever an ID changes. Decision APIs are brand new (Oct-Nov 2026), so wrap them behind an interface with a deterministic fallback.

## 3. Interaction patterns worth stealing
- **Speculative buffers with abort on change** (spaceship): prefetch the neighbouring knob positions on dwell, and drop or cancel when the knob moves backward. [V]
- **Generator plus judge loop**: a fast LLM writes, a 150-250 ms decision pass scores focus, risk or fit, and the UI shows the scores as heat or chips (spaceship, Stitch). [V]
- **Scrub through alternatives**: cached variants on a slider, with only the diff animated. It costs nothing on pointermove because the variants already exist. [V spaceship; E for diff]
- **Reader, not writer** (Foolscap): surface "facts that don't agree" between the letter and the CV or ad, rather than generating more text. This is the natural UI for the truth guard. [V]
- **Streaming structured UI**: stream a compact DSL or partial JSON and render each component as its fields arrive (OpenUI, dsh-generative-ui). [V]
- **Semantic sliders as vector maths**: move along embedding directions and re-rank locally. This is cheap, deterministic and runs at 60 FPS. kemudi is the activation-level version. [V kemudi; E for Wavelength]
- **Calibrated abstain**: show "not sure" instead of a confident wrong chip (Jeff). [V]
- Voice is cheap (Groq Whisper turbo at $0.04/hour [V]) but low priority, and only for non-CV commands [E].

## 4. Six ideas for Wavelength, ranked by "feels like 2027" impact (cost in USD; GBP is about x0.78 [E])
Rules applied: CV text goes only to Vertex EU or Cerebras. No model call on pointermove, only on release or dwell (~150 ms) unless on-device. Every generated claim passes the truth guard. Latency is [E] except where it comes from the bake-off.
**Build order differs from rank: 3 (guard) first, then 2, 1, 4, 5, 6.**
Status against `.tsf/plan.md` [V]: idea 1 is the owner's stated plan, and this note adds prefetch, the judge and the guard. Idea 2 extends the planned steered-vector maths (GH-13, "Stretch" in JR-10). Idea 4 extends JR-13's planned per-bullet "Job to Me" slider ("instant, no network") to letter sentences. Ideas 3, 5 and 6 are new as UI.

1. **Letter knobs (spaceship-lite) on one paragraph.** [Effort M]
   - Moment: drag "tone / evidence / company-focus" knobs beside a paragraph and the paragraph re-flows within half a second of letting go. Dwell prefetches ±1 knob step.
   - Tech: Cerebras qwen-3.8-27b with `reasoning_effort: none`, the bake-off winner for live rewrites [V cerebras-bakeoff.md]. Use AbortController and a cache keyed by (paragraph hash, knob vector). Render in a Worker plus a single DOM swap.
   - Latency: ~0.45-0.6 s per settle, given a measured 0.43 s time to first token [E]. Prefetch hides most of it.
   - Cost: ~1.2k in + 150 out = **$0.0014 per call**. 3 speculative calls per settle is $0.004, and 200 settles a month is about **$0.85** [E, from V prices].
   - Risk: invented facts (qwen made ~5 per full letter [V bake-off]). Gate with the local truth guard in idea 3. Model churn (Qwen ID).
2. **Semantic sliders that re-rank the job radar live.** [Effort S-M]
   - Moment: drag "research to product", "startup to corporate" or "ML to backend", and the job list re-orders under the cursor at 60 FPS with FLIP animation.
   - Tech: the plan already defines `steered = (base + Σ w_i·d_i)/‖…‖` with exact per-concept contributions, but it applies them on the server through PATCH and rematch [V plan.md].
     New: run the same maths in a Worker on the cached top-N job vectors while dragging, which is a 384-dimension dot product per job and takes under 5 ms [E]. Commit the PATCH on release.
   - Cost: **$0 per drag**. Embedding new ads costs $0.15/M tokens [V], so 3k ads × 600 tokens is about $0.27 a month.
   - Risk: redundant sliders. The spike's writing lenses had cosine 0.68-0.84 with each other [V steering-spike/directions_cosine.json], so orthogonalise the concept directions (GH-17 already plans this).
3. **Truth-guard "reader" pane with live highlights** (Foolscap pattern). [Effort S]
   - Moment: every number, organisation or tool in the generated letter is underlined. Green means found in the CV, ad or research facts; red means unsupported. Clicking a red one offers "remove" or "rephrase".
   - Tech: deterministic and local. Extract entities and numbers, then fuzzy-match them against the facts list. It runs on every keystroke in under 10 ms [E].
     Optionally add a Cerebras gpt-oss-120b judge on release, which allows 1K RPM [V]. Gemini Decision would be ideal, but it is not on Vertex, so it is not allowed for CV text.
   - Cost: $0 local; ~$0.0005 per judge call [E].
   - Risk: false positives on paraphrase. This idea makes ideas 1 and 4 safe to ship, so build it first.
4. **Alternatives scrubber with live diff.** [Effort S once idea 1 exists]
   - Moment: hold on a sentence and get 4 variants. Scrub left and right and see a word-level diff morph in place. Releasing commits the variant.
   - Tech: a single Cerebras call returns a JSON array of 4 variants. Scrubbing and diffing are client-only, so pointermove costs $0.
   - Latency: ~0.5-0.7 s once per hold [E].
   - Cost: ~1.2k in + 500 out qwen = **$0.002 per hold** [E].
   - Risk: variants converge. Prompt for spread along one named axis.
5. **Decision-model screening of public job ads** (no CV text). [Effort M]
   - Moment: type any yes/no in plain English, for example "sponsors visas and mentions Rust". Press enter and chips light up across the radar.
   - Tech: Gemini Decisions API on ad text only; answering "up to 1,000 questions" in one pass is a fit [V]. Precompute 10 standing questions at ingest.
   - Latency: 150-250 ms per request [V vendor claim].
   - Cost: 600 tokens × $0.10/M = **$0.00006 per ad**. 3k ads × 10 standing questions in one pass is about $0.18 a month. Ad-hoc query over 200 ads is about $0.012 [E from V price].
   - Risk: brand-new API (Nov 2026) and AI Studio data terms. Use an interface with a local Jeff fallback.
6. **Streaming company-research cards that feed the letter.** [Effort M]
   - Moment: open a job and cards stream in (product, size, funding, competitors), each field showing a spinner then a value plus a source link and confidence. Confirmed fields become the letter's facts list.
   - Tech: Vertex EU Flash-Lite with grounding, streaming partial JSON into components.
   - Cost: ~10k in + 1.5k out = **$0.0053 per job** [V prices]. Grounding is free under 5,000 queries a month [V], which covers the owner's volume.
   - Latency: 3-8 s total, with the first card at about 1 s [E].
   - Risk: grounding fee and hallucinated facts. Show the source per field and let unsourced fields abstain.

Not ranked:
- On-device ghost text through Chrome's Prompt API: stable in Chrome 148 [V], and allowed per keystroke because it runs on device. But the Rewriter API is still in trial, quality is unknown, and the model download costs memory on a 16 GB Mac [E].
- Desert Ant Redact (12 MB, on device) to strip PII before anything goes to Cerebras. Cheap and worth an S-sized spike [V numbers; E for fit].

Budget check [E]: ideas 1-6 at the volumes above (including idea 6 at ~100 jobs a month, about $0.53) come to about $2-2.5 a month, roughly GBP 1.6-2. That leaves headroom inside GBP 5.
