# Steering runtime and GCP deployment research (2026-12-02)

Labels: [V] verified this session (fetched with curl via Bash), [M] from memory, [E] my estimate.
Web access worked. Pages were fetched with curl and text-stripped; cloud.google.com pages are the
current docs as of today.

## TL;DR
1. Ollama cannot do activation steering: llama.cpp control-vector support was requested in an open issue
   (ollama/ollama#8110) and an open PR (#8148), neither merged [V, GitHub search API]. Do not use Ollama for steering.
2. llama-server takes `--control-vector-scaled FILE:SCALE` and `--control-vector-layer-range` only as startup flags.
   Its README documents no per-request control-vector field. Per-request scaling exists only for LoRA [V, server README].
   The C API `llama_set_adapter_cvec()` can change vectors at runtime, but you need your own wrapper [V, llama.h].
3. Easiest "change per token, no reload" path: a forward hook on the decoder layers that adds `sum(w_i * v_i)` from a
   mutable tensor. This is repeng's design: `set_control(vector, coeff)` mutates the wrapper in place [V, repeng source].
   The same hook works under PyTorch (MPS/CUDA) and, with a small wrapper class, under MLX [M].
4. Best local "drag and watch" runtime: MLX (mlx-lm) with Qwen2.5-1.5B/3B-Instruct 4-bit and a custom layer wrapper
   (~60-130 tok/s on M1 Pro [E]). Fallback is PyTorch MPS fp16 (~15-35 tok/s [E]), which is simpler and still fine for a demo.
5. Demos (Neuronpedia steer, Goodfire Ember, Golden Gate Claude) re-generate on each message/slider change. I found no
   evidence of true mid-stream steering. Doing it mid-stream (coefficient read every token) is the differentiator.
6. Cloud: Cloud Run GPU L4 is $0.0001867/s GPU only, about $0.00029/s with the minimum 4 vCPU/16 GiB [V price page].
   Scale-to-zero works, instance start ~5 s, and the first deploy auto-grants 3 L4 quota [V GPU docs/quota page].
7. ~1 GPU hour/month is roughly $1.05 (about £0.80) if billing stops with activity, and £1-3 realistically
   once idle tail, cold starts and image storage are counted [E].
8. Firebase Hosting can rewrite `/api/**` to Cloud Run, but has a hard 60 s request timeout and needs a public
   (not "internal") Cloud Run ingress [V]. For long SSE streams, call the Cloud Run URL directly with CORS.
9. Keep the Artifact Registry image small: free tier is 0.5 GiB then ~$0.10/GiB-month [V]. A CUDA PyTorch image is
   several GB [E], so use cleanup policies and keep weights in GCS or a lean image.
10. Honest alternative: a CPU-only Cloud Run service with a 0.5B-1.5B model stays inside the free tier but will be
    slow (~5-15 tok/s [E]). The GPU path is the one that "feels fast".
11. Recommended: Qwen2.5-3B-Instruct (or 1.5B) + repeng-style PCA vectors, layers ~40-75% depth, per-token coefficient read.
12. Biggest risk: multi-vector interference and incoherence at high scale. Normalise, cap total norm, and expose a "strength" master dial.

---------------------------------------------------------------------------------------------------

# PART A: Fast activation steering

## A1. Libraries and runtimes

| Tool | How steering is applied | Change per request / per token without reload? | Speed notes |
|---|---|---|---|
| repeng | `ControlModel` wraps chosen decoder layers; each layer's output gets `+ coeff * direction`. `set_control(vec, coeff, normalize=, operator=)`, `reset()` [V: https://raw.githubusercontent.com/vgel/repeng/main/repeng/control.py, curl] | Yes. `set_control` just rewrites per-layer tensors; no reload. Safe to call between tokens if you drive your own decode loop [E] | HF transformers speed. README: "Train a vector in less than sixty seconds" [V: https://raw.githubusercontent.com/vgel/repeng/main/README.md]. README example uses Mistral-7B layers -5..-18 and strengths -2.2..2.2 [V] |
| steering-vectors (pip) | PyTorch/HF; train CAA-style vectors and apply with a context manager (`vector.apply(model)`) [V README exists: https://raw.githubusercontent.com/steering-vectors/steering-vectors/main/README.md; API detail M] | Yes, by re-entering the context with a new multiplier [M] | HF speed |
| nnsight | Tracing/intervention on HF models; can run remotely on NDIF [M] | Possible but tracing adds overhead; built for research, not low-latency loops [M] | Not recommended for a live loop [E] |
| TransformerLens | `HookedTransformer` with `add_hook(resid_post hook)` [M] | Yes (hooks are closures) | Slower than HF and supports a limited model list; small-model research tool [M] |
| SAELens | SAE training/loading (Gemma Scope etc.) and steering via SAE decoder directions [V repo README fetched: https://raw.githubusercontent.com/jbloomAus/SAELens/main/README.md; details M] | Yes (add decoder row * scale) | Only useful if you go the SAE-feature route |
| EasySteer | vLLM fork. Steering spec is passed per request, in the `steering` field of an OpenAI-compatible request (`extra_body`); vectors can be preloaded server-side; v0.29.0 Sep 2026 on vLLM 0.29 [V: https://raw.githubusercontent.com/ZJU-REAL/EasySteer/main/README.md and https://zju-real.github.io/EasySteer/latest/user-guide/openai-server/] | Yes, per request, with different vectors batched together [V in docs: "serve baseline and steered requests from one engine"] | High throughput on CUDA; needs a CUDA box (not Mac) [M]. Per-token mid-stream change would need a new request [E] |
| vLLM (upstream) | No native steering API that I verified this session. EasySteer is the fork that adds it [V] | n/a | n/a |
| llama.cpp | `--control-vector FILE`, `--control-vector-scaled FILE:SCALE,...`, `--control-vector-layer-range START END` [V: https://raw.githubusercontent.com/ggml-org/llama.cpp/master/tools/server/README.md and tools/cvector-generator/README.md]. `llama-cvector-generator` makes the GGUF vector from paired prompts using PCA or `--method mean` [V cvector README]. README tip: works better on layers above 10 [V] | llama-server: startup flags only. The README's per-request `lora` field has no control-vector equivalent [V]. C API `llama_set_adapter_cvec(ctx, data, len, n_embd, il_start, il_end)` can set it at runtime [V: include/llama.h]. So you must embed llama.cpp via C/bindings or patch the server [E] | Metal-fast; GGUF Q4 |
| MLX / mlx-lm | Models are plain Python modules. There is no hooks API that I verified. You wrap/replace `model.layers[i]` with a class that calls the original and adds `scale * vec` [M, README fetched but has no steering text: https://raw.githubusercontent.com/ml-explore/mlx-lm/main/README.md] | Yes: the wrapper reads an `mx.array` you mutate between tokens; custom `generate_step` loop recommended [E] | Fastest on Apple Silicon [E] |
| Ollama | No steering. Requests for control vectors: open issue ollama/ollama#8110 "Support llama.cpp's Control Vector Functionality" and open PR #8148 [V: GitHub search API `repo:ollama/ollama control vector`, curl, 2026-12-02]. Its API docs mention no hooks [V: docs/api.md grep for steer/control/hook returned nothing] | No | Keep Ollama for nomic-embed-text/embeddings only [E] |

Implication: of everything that exists, only (a) a custom PyTorch hook loop, (b) MLX wrapper, or (c) llama.cpp via C API let you
change the coefficient between tokens. vLLM/EasySteer changes per request only.

## A2. Real-time steering demos and products

- Neuronpedia steer: pick a model, add SAE features (search by explanation) or custom vectors, set a slider per feature
  (positive adds, negative removes); the default and steered models both reply side by side after you send a message [V:
  https://docs.neuronpedia.org/steering]. So it re-generates per message, not mid-stream. It has an API and
  hosts models with inference enabled (e.g. Gemma-2 variants [M]). Latency comes from GPU-hosted small models, not tricks [E].
- Goodfire Ember / "Paint with Ember": hosted API over Llama 3.1 8B / 3.3 70B SAE features; a "variant" is edited with
  feature weights and then chat completions are re-run. "Paint with Ember" applied the idea to image models [M, not
  re-verified; the product may have changed since 2025]. Behaviour is per-request re-generation [M].
- Golden Gate Claude (Anthropic, May 2024): a feature found with a sparse autoencoder on Claude 3 Sonnet was clamped high
  for a 24-hour public demo [M]. A fixed steering setting, not a live slider.
- vgel/repeng demos: notebooks and blog "Representation Engineering Mistral-7B an Acid Trip" with fixed strengths in
  loops [V README link; M content]. A few community UIs add sliders but re-run generation [M].
- Spider-chart / multi-slider live steering: I did not find one. Treat this as a differentiator [E, absence of evidence].
- How they get low latency: small models on GPU, short outputs (64-200 tokens), streaming, and a hook that adds one vector
  per layer (a rounding-error cost vs the matmuls) [E]. Nobody I found steers mid-stream. All restart.

Design implication for "drag and watch": two strategies, both cheap:
1. Restart: on slider release (or debounced ~150 ms) abort the stream and regenerate from the same prompt. Feels live if
   prefill is short and tok/s is above ~40 [E].
2. Mid-stream: keep one generation loop; each decode step reads the current weights, so the already-written prefix stays
   and the continuation shifts. Visible change within a few tokens [E]. Needs a second channel for the slider (POST/WebSocket).
   Cloud Run supports WebSockets [V: nav listing "Stream with WebSockets"]; SSE is one-way so pair it with POST to the same instance.

## A3. Which small models steer well; layers; scales; failure modes

- Model choice [M/E]: Qwen2.5-1.5B/3B-Instruct and Llama-3.2-1B/3B-Instruct have widespread community use with
  repeng/CAA-style vectors. Gemma-2-2B is the one with open Gemma Scope SAEs (residual SAEs at every layer) on
  Neuronpedia, so pick it only if you want named SAE features rather than contrast-pair vectors [M]. Qwen3.5 (installed in
  Ollama) I could not verify for steering. If it uses a hybrid/linear-attention block layout, the decoder-layer output
  residual is still hookable, but check `model.layers[i]` structure first [E]. Use a model with a plain Llama-like layout
  for lowest risk.
- Contrast-pair vectors from your Concept examples: repeng builds a dataset of positive/negative texts, collects hidden
  states per layer, takes differences and PCA's them [V README + M]. CAA mean-difference is the simple variant, and llama.cpp
  offers `--method mean` or PCA [V]. With only "a few" examples per Concept, mean-difference is more stable than PCA [E];
  augment by templating (a persona/suffix grid like repeng's `make_dataset`) to ~30-100 pairs [V README shows templated dataset].
- Layers: repeng example uses the last 5 to 18 layers of a 32-layer model, i.e. roughly layers 14-27 [V]. llama.cpp advises
  layers above 10 [V]. Rule of thumb for 24-36 layer small models: apply over ~35-75% of depth [E]. Start with a band, sweep.
- Coefficients: repeng example coefficients are +-1 to +-2.2 with unit-scaled directions [V]. Coherence usually falls off beyond
  a model-specific threshold [M]. Use `normalize=True`-style rescaling to the original activation norm [V: repeng
  `normalize` option] and calibrate the max slider to the largest coefficient that stays fluent on ~20 test prompts [E].
- Failure modes [M/E]: (1) repetition/gibberish at high coefficient; (2) vectors contaminated by dataset format (length,
  tone) rather than the concept; (3) multi-vector interference: summed vectors are not orthogonal, so one Concept's
  slider can change another's effect. Mitigate by orthogonalising (Gram-Schmidt) the Concept set, capping the L2 norm of the
  total added vector, and fixing the sign convention (spoke 0 = no vector). (4) Steering strength interacts with prompt
  length and chat template. (5) Instruction models resist steering at low layers, so tune per model.
- Spoke weights map to coefficients: `delta = sum_i w_i * v_i`, with `w_i` in [-1,1] times a per-concept calibrated max [E].

## A4. Tokens/sec on M1 Pro (16 GB, 200 GB/s unified memory [M])

I did not find a clean, current, same-model benchmark during this session, so the figures are estimates derived from the
memory-bandwidth bound (decode tok/s ~ bandwidth / bytes read per token) and recalled community reports.

| Model (weights size) | MLX 4-bit | llama.cpp Metal Q4_K_M | PyTorch MPS fp16 |
|---|---|---|---|
| 0.5B (~0.3 GB q4 / 1 GB fp16) | 200-300 [E] | 150-250 [E] | 25-50 [E] |
| 1.5B (~1 GB q4 / 3 GB fp16) | 100-150 [E] | 80-130 [E] | 15-35 [E] |
| 3B (~2 GB q4 / 6 GB fp16) | 55-85 [E] | 45-70 [E] | 8-20 [E] |

- PyTorch MPS is dominated by per-token kernel-launch overhead and has no fused decode path, so it sits far below the
  bandwidth bound [E]. llama.cpp discussion for M-series speeds (Llama-2 7B Q4 around 35-40 tok/s on M1 Pro) is the
  anchor for scaling [M: ggml-org/llama.cpp discussion "Performance of llama.cpp on Apple Silicon M-series"].
- Prefill is fast for short prompts. A briefing prompt of a few hundred tokens adds ~0.2-1 s on 1.5B-3B [E].
- Action: measure on your machine in 10 minutes (`python -m mlx_lm.generate` vs HF MPS) before locking in. mlx-lm is not
  installed locally yet (user's note), so `pip install mlx-lm` first.

## A5. Recommendation

Local dev: MLX + Qwen2.5-1.5B-Instruct-4bit (or 3B for quality) with a layer-wrapper that reads a shared `mx.array` of
the summed vector each step. If MLX wrapping proves fiddly, use HF transformers on MPS plus repeng's `ControlModel` (the
code is ~200 lines and already works) and accept ~20-30 tok/s. Keep Ollama only for nomic-embed-text.
Vector building: do it offline (HF + repeng/CAA at train time), save `.npy` per Concept per layer, load at runtime.
Cloud: one container running HF transformers/PyTorch on the L4 with the same hook code (fp16 or bf16 3B, ~6 GB VRAM
of 24 GB; expect ~30-60 tok/s [E]). Same code path as dev, no vLLM needed for 5 users. Consider EasySteer only if
you later need many concurrent users [E].

---------------------------------------------------------------------------------------------------

# PART B: Google Cloud at about £0-5/month

## B1. Cloud Run GPU (L4)

- Types: L4 24 GB, RTX PRO 6000 Blackwell [V: https://cloud.google.com/run/docs/configuring/services/gpu]. One GPU per instance [V].
- Minimum size for L4: 4 CPU and 16 GiB memory [V, same page].
- Regions for L4 include asia-southeast1, europe-west1 (Belgium), europe-west4 (Netherlands), us-central1; asia-south1 by invitation [V].
  No London (europe-west2) in the list I saw (list was truncated by my text grep, so re-check) [V/E].
- Scale to zero: supported ("can scale down to zero when not in use") [V]. Instance start ~5 s, container can use GPU as
  soon as startup finishes [V]. Model loading time is on top: weights from GCS or baked image, 10-40 s for a 3B model [E].
- Billing: instance-based billing is required for GPU. Scale-to-zero is still allowed; minimum instances are billed at the
  full rate even when idle; no per-request fees [V].
- Price (Tier 1, non-zonal-redundancy): GPU L4 $0.0001867/s ($0.672/h); with zonal redundancy $0.0002909/s [V: https://cloud.google.com/run/pricing].
  Instance-based CPU $0.000018/vCPU-s and memory $0.000002/GiB-s at Tier 1 [V, same page, first column]. Other regions and tiers differ.
- Free tier (instance-based billing, based on us-central1): 240,000 vCPU-s and 450,000 GiB-s/month [V]. GPU seconds are not in
  the free tier list I saw [V/E]. A 4 vCPU x 1 h = 14,400 vCPU-s and 16 GiB x 3600 s = 57,600 GiB-s, so CPU+RAM for ~1 hour are free [E].
- Quota: the docs say a project using nvidia-l4 in a region for the first time is automatically granted 3 GPU quota (zonal
  redundancy off) when the first deployment is created. More needs a quota-increase request [V: https://cloud.google.com/run/quota
  and the GPU page]. So the "default zero, must request" worry is outdated on this evidence. Billing must be enabled [M].
- Cost for ~1 h/month [E]: GPU 3600 x 0.0001867 = $0.67; CPU+RAM beyond free tier: ~$0 if within free allowance, else
  4 x 3600 x 0.000018 + 16 x 3600 x 0.000002 = $0.26 + $0.12 = $0.38. Total ~$0.67-1.05 ($1.05 ~ £0.80) for 1 billed hour.
  Cold starts and the idle tail after the last request (instance stays alive for a while, up to ~15 min [M]) are billed,
  so budget 3-5x: ~£2-4 per month if you demo several times. Cap with max-instances=1 and a budget alert (B4).

## B2. Fast deploys

- `gcloud run deploy SERVICE --source . [--gpu 1 --gpu-type nvidia-l4]` is documented for GPU services [V GPU page]. Source
  deploys use Cloud Build + buildpacks/Dockerfile and push to an Artifact Registry repo (`cloud-run-source-deploy`) [M].
  GPU images are multi-GB, so builds are slow (minutes) [E]. Pattern: build the image once (heavy CUDA/torch layers cached
  by Docker layer order), keep weights in a GCS volume mount or download at start [V nav lists Cloud Storage volumes; M].
- Cloud Build GitHub trigger on push to main: build+deploy; free build minutes exist (120/day on the default machine
  [M, verify]). Cloud Deploy (delivery pipelines/promotion) is overkill for one dev and 5 users [E].
- Frontend options:
  - Firebase Hosting: free Spark tier [M: ~10 GB storage, 360 MB/day transfer; verify]. GitHub integration deploys to live on
    merge and to a preview channel per PR with a stable URL updated on each commit [V: https://firebase.google.com/docs/hosting/github-integration].
    That is Vercel-style previews.
  - Firebase App Hosting: Next.js/Angular SSR on Cloud Run/Cloud Build, requires the Blaze plan [M]; unnecessary for a SPA.
  - Vercel Hobby: fastest dev experience, free; but the brief wants GCP showcase [E].
  - Recommendation: static Vite/React SPA on Firebase Hosting + Cloud Run for APIs [E].
- Rewrite `/api/**` to Cloud Run: yes. `firebase.json` `rewrites: [{source, run: {serviceId, region}}]` [V:
  https://firebase.google.com/docs/hosting/cloud-run]. Constraints [V same page]: Cloud Run ingress must allow public/all traffic
  (restricted ingress gives 403 unless you use a Global external ALB + serverless NEG, which adds cost/complexity);
  Hosting enforces a 60 s request timeout (504); `pinTag: true` pins rewrites to a revision and previews work on channels [V].
  Consequence: great for short JSON calls (subscribe, match). For the long SSE/streaming steer, connect from the browser
  straight to the Cloud Run URL with CORS [E].

## B3. Request-driven scale-to-zero patterns

- Pub/Sub push to Cloud Run: push subscription with OIDC token; Cloud Run requires `roles/run.invoker` for the
  subscription's service account [M: https://cloud.google.com/run/docs/triggering/pubsub-push]. Fits "new item published"
  fan-out; at-least-once so make handler idempotent [M]. Ack deadline up to 10 min [M].
- gRPC between Cloud Run services: unary gRPC is supported; enable HTTP/2 end-to-end with `--use-http2` [V: Cloud Run
  downgrades HTTP/2 to HTTP/1 by default; see https://cloud.google.com/run/docs/triggering/https-request]. For service-to-service
  auth, fetch an ID token from the metadata server with audience = callee URL and send `Authorization: Bearer` [M].
  Internal ingress ("internal" or "internal-and-cloud-load-balancing") needs the caller to be in the same VPC/project path
  (e.g. via VPC egress), which adds complexity [M]. For 5 users, simple HTTPS+IAM between services is enough [E].
- In-memory index on scale-to-zero: on start, download an index snapshot (e.g. a `.npy` of normalised float32 embeddings +
  JSON metadata, tens of MB) from GCS, then serve. Write a new snapshot on publish via Pub/Sub-triggered builder [E].
  Cloud Storage volume mounts are also an option [V nav lists them]. Use lazy load with a `/ready` check and startup probe.
- Startup CPU boost: gives extra CPU during startup and 10 s after; boosted CPU 0-1 -> 2, 2 -> 4, 4 -> 8 [V:
  https://cloud.google.com/run/docs/configuring/services/cpu]. Billed at boosted amount. Useful for CPU services (the
  index loader/matcher), irrelevant to GPU model load [E].
- Cold-start mitigation without min-instances: frontend "wake" ping (`GET /healthz` on page load, on the first Concept edit
  and on tab focus) so the GPU instance warms while the user reads the page [E]. Show "warming up (~20-40 s)" UI.
  min-instances=1 on the GPU would cost about $0.0003/s x 86400 x 30 = ~$750/month, so never [E from V prices].
- SSE: Cloud Run supports streaming HTTP responses with `Transfer-Encoding: chunked`, no config needed [V:
  https://cloud.google.com/run/docs/triggering/https-request]. Request timeout default 5 min, configurable to 60 min [V:
  https://cloud.google.com/run/docs/configuring/request-timeout]. Concurrency: default 80 per instance [M]; set concurrency
  ~4-8 for the GPU service so streams do not starve each other, and max-instances=1 so sliders and stream hit the same
  process [E]. If the slider channel is a separate POST, add a session ID and keep a dict of live sessions in memory [E].
  Disable response buffering (flush per token) and send comment heartbeats to avoid proxies timing out [E].
- Worker pools: Cloud Run worker pools are for non-HTTP, pull-based background workloads (e.g. Pub/Sub pull, queue consumers)
  [V: nav "Deploy worker pools", "Autoscale worker pools with Pub/Sub pull subscriptions"; M on semantics]. They have no
  request endpoint so are not relevant to a request-driven steering UI [E].

## B4. Keyless deploy, registry hygiene, budgets (one line each)

- Workload Identity Federation for GitHub Actions: use `google-github-actions/auth` with `workload_identity_provider` and
  `service_account`, job permission `id-token: write` [V repo README fetched:
  https://github.com/google-github-actions/auth ; raw README fetched, 27 KB].
- Artifact Registry cleanup policies: delete/keep rules by tag state, prefix, age, with dry run [V:
  https://cloud.google.com/artifact-registry/docs/repositories/cleanup-policy]. Free storage is the first 0.5 GiB/month, then
  $0.000136986 per GiB-hour (~$0.10/GiB-month) [V: https://cloud.google.com/artifact-registry/pricing]. Keep 1-2 recent
  images (e.g. delete untagged and older than 1 day, keep the 2 most recent) [E]. A 6 GB CUDA image would cost ~$0.55/month [E].
- Budget alerts: Cloud Billing budgets with thresholds (50/90/100%) and Pub/Sub notifications; note budgets alert but do not
  cap spend [V page exists: https://cloud.google.com/billing/docs/how-to/budgets; no-cap behaviour M]. Set a £5 budget; optionally
  a Pub/Sub-triggered function that disables billing or sets max-instances=0 [M].

## Open items and caveats
- Gemma/Qwen3.5 steering quality and the MLX layer-wrapper approach are from memory and need a 1-hour spike.
- Throughput table in A4 is estimated; measure before committing.
- Firebase free-tier numbers, Cloud Build free minutes, and Pub/Sub push details are [M]; verify before relying on them.
- GPU image size and model-load time (cold start total) are [E]; measure with a real image. If cold start >45 s feels bad,
  stage the UI so the briefing panel shows "waking GPU" while matching (CPU service) already returns results.
