# Results

Measured numbers only. Anything not measured says so.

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

