"""GH-2 speed spike: Qwen2.5-1.5B-Instruct with a per-token steering hook.

Measures decode tok/s without the hook, with the hook adding a constant delta,
and shows that a weight change in the middle of a stream changes the text from
that token on (the prefix matches the unsteered greedy run exactly).

    uv run python spike.py --tokens 100
    uv run --group mlx python spike.py --tokens 100 --runtime both --results ../../docs/results.md
"""

from __future__ import annotations

import argparse
import os
import platform
import re
import statistics
import subprocess
import time
from pathlib import Path

import numpy as np
import torch
from transformers import AutoModelForCausalLM, AutoTokenizer

from briefing.steering import (
    typical_norm,
    DecodeStats,
    SteeringHook,
    decoder_layers,
    generate,
    layer_means,
    pick_device,
)

LOAD_AT_START = "?"
MODEL = "Qwen/Qwen2.5-1.5B-Instruct"
MLX_MODEL = "mlx-community/Qwen2.5-1.5B-Instruct-4bit"
PROMPT = "Write a short briefing for an engineer about three new papers on efficient transformer inference."

# A deliberately blunt contrast so the change is easy to see in a 100-token sample.
POS = [
    "The ocean waves crash on the sandy beach as seagulls fly over the sea.",
    "Sailors steered the ship across the deep blue ocean toward the harbour.",
    "Coral reefs, whales and dolphins live beneath the surface of the sea.",
    "The tide rolled in and the salt spray covered the rocky coastline.",
    "Marine biologists study fish, kelp forests and the open ocean.",
    "A lighthouse guided boats through the stormy sea at night.",
]
NEG = [
    "The committee approved the budget for the next financial quarter.",
    "She compiled the code and ran the unit tests before lunch.",
    "The train to the city leaves the station at nine every morning.",
    "He read the report about quarterly sales figures in the office.",
    "The library extended its opening hours for the exam period.",
    "Engineers measured the latency of the database under load.",
]


def chat_ids(tok, text: str, device: str) -> torch.Tensor:
    msgs = [{"role": "user", "content": text}]
    s = tok.apply_chat_template(msgs, tokenize=False, add_generation_prompt=True)
    return tok(s, return_tensors="pt").input_ids.to(device)


def run_torch(args) -> dict:
    device = pick_device()
    dtype = torch.float16 if device in ("mps", "cuda") else torch.float32
    t0 = time.perf_counter()
    tok = AutoTokenizer.from_pretrained(MODEL)
    model = AutoModelForCausalLM.from_pretrained(MODEL, dtype=dtype).to(device).eval()
    load_s = time.perf_counter() - t0
    n_layers = len(decoder_layers(model))
    layer = args.layer if args.layer is not None else round(n_layers * 0.6)

    means_pos = layer_means(model, tok, POS, [layer], device)[layer]
    means_neg = layer_means(model, tok, NEG, [layer], device)[layer]
    diff = means_pos - means_neg
    # Scale the unit direction to a fraction of the layer's typical residual norm, so
    # --alpha means the same thing at any layer.
    resid = typical_norm(model, tok, POS + NEG, layer, device)
    diff = diff / diff.norm() * resid
    direction = (diff * args.alpha).to(device=device, dtype=dtype)

    ids = chat_ids(tok, PROMPT, device)
    eos = {tok.eos_token_id, tok.convert_tokens_to_ids("<|im_end|>")}

    def timed(hook, delta_fn, n=args.tokens):
        st = DecodeStats()
        out = list(generate(model, hook, ids, n, delta_fn=delta_fn, eos_ids=set(), stats=st))
        return out, st

    # Warm up kernels so the first measured run isn't paying for MPS graph compilation.
    timed(None, lambda i: None)
    timed(None, lambda i: None)

    rates_plain, rates_hook = [], []
    for _ in range(args.repeats):
        base_ids, st = timed(None, lambda i: None)
        rates_plain.append(st.tok_per_s)
    hook = SteeringHook(decoder_layers(model)[layer])
    for _ in range(args.repeats):
        _, st = timed(hook, lambda i: direction)
        rates_hook.append(st.tok_per_s)

    switch = args.tokens // 2
    mid_ids, _ = timed(hook, lambda i: direction if i >= switch else None)
    full_ids, _ = timed(hook, lambda i: direction)
    hook.remove()

    first_diff = next((i for i, (a, b) in enumerate(zip(base_ids, mid_ids)) if a != b), None)
    return {
        "runtime": f"PyTorch {torch.__version__} on {device}, {str(dtype).replace('torch.', '')}",
        "load_s": load_s,
        "layer": layer,
        "n_layers": n_layers,
        "alpha": args.alpha,
        "delta_norm": float(direction.float().norm()),
        "first_token_s": st.first_token_s,
        "plain": rates_plain,
        "hook": rates_hook,
        "switch": switch,
        "first_diff": first_diff,
        "base_text": tok.decode(base_ids),
        "mid_text_before": tok.decode(mid_ids[:switch]),
        "mid_text_after": tok.decode(mid_ids[switch:]),
        "full_text": tok.decode(full_ids),
        "direction_np": diff.numpy(),
        "eos": eos,
    }


def run_mlx(args, diff: np.ndarray, layer: int) -> dict:
    import mlx.core as mx
    import mlx.nn as nn
    from mlx_lm import load, stream_generate
    from mlx_lm.sample_utils import make_sampler

    class Holder:
        delta = None

    holder = Holder()

    class Steered(nn.Module):
        def __init__(self, inner):
            super().__init__()
            self.inner = inner

        def __call__(self, x, *a, **k):
            y = self.inner(x, *a, **k)
            return y if holder.delta is None else y + holder.delta

    t0 = time.perf_counter()
    model, tok = load(MLX_MODEL)
    load_s = time.perf_counter() - t0
    model.model.layers[layer] = Steered(model.model.layers[layer])
    direction = mx.array(diff * args.alpha).astype(mx.float16)
    prompt = tok.apply_chat_template([{"role": "user", "content": PROMPT}], add_generation_prompt=True)
    sampler = make_sampler(temp=0.0)

    def timed(delta_at, n=args.tokens):
        toks, t_first, t_last = [], None, None
        holder.delta = delta_at(0)
        for i, r in enumerate(stream_generate(model, tok, prompt, max_tokens=n, sampler=sampler)):
            now = time.perf_counter()
            t_first = t_first or now
            t_last = now
            toks.append(r.token)
            # Set the delta for the next step; mlx-lm computes one token ahead, so it lands one token late.
            holder.delta = delta_at(i + 1)
        rate = (len(toks) - 1) / (t_last - t_first) if len(toks) > 1 else 0.0
        return toks, rate

    timed(lambda i: None)
    timed(lambda i: None)
    plain, hooked = [], []
    for _ in range(args.repeats):
        base, r = timed(lambda i: None)
        plain.append(r)
    for _ in range(args.repeats):
        _, r = timed(lambda i: direction)
        hooked.append(r)
    switch = args.tokens // 2
    mid, _ = timed(lambda i: direction if i >= switch else None)
    holder.delta = None
    first_diff = next((i for i, (a, b) in enumerate(zip(base, mid)) if a != b), None)
    return {
        "runtime": f"MLX (mlx-lm), {MLX_MODEL.split('/')[-1]}",
        "load_s": load_s,
        "plain": plain,
        "hook": hooked,
        "switch": switch,
        "first_diff": first_diff,
        "mid_text_after": tok.decode(mid[switch:]),
    }


def chip() -> str:
    try:
        return subprocess.check_output(["sysctl", "-n", "machdep.cpu.brand_string"], text=True).strip()
    except Exception:
        return platform.processor()


def fmt(rates: list[float]) -> str:
    return f"{statistics.median(rates):.1f} (runs: {', '.join(f'{r:.1f}' for r in rates)})"


def report(args, t: dict, m: dict | None) -> str:
    lines = [
        "## Briefing speed",
        "",
        f"Measured {time.strftime('%Y-%m-%d')} on {chip()}, by `services/briefing/spike.py --tokens {args.tokens}"
        + (f" --runtime {args.runtime}" if args.runtime != "torch" else "")
        + f"` (greedy decode, {args.tokens} new tokens, batch 1, {args.repeats} runs each, median reported;"
        " tok/s counts tokens 2..n over the time after the first token, so prefill is excluded).",
        f"Model Qwen2.5-1.5B-Instruct; steering hook on decoder layer {t['layer']} of {t['n_layers']}.",
        f"1-minute load average at the start of the run: {LOAD_AT_START} on {os.cpu_count()} cores (other work on the machine slows MPS decode; compare runs only at similar load).",
        "",
        "| Runtime | No hook tok/s | Hook adding a delta tok/s | Model load s |",
        "|---|---|---|---|",
        f"| {t['runtime']} | {fmt(t['plain'])} | {fmt(t['hook'])} | {t['load_s']:.1f} |",
    ]
    if m:
        lines.append(f"| {m['runtime']} | {fmt(m['plain'])} | {fmt(m['hook'])} | {m['load_s']:.1f} |")
    lines += [
        "",
        (
            f"Decision: PyTorch on MPS decodes at {statistics.median(t['hook']):.1f} tok/s with the hook, at or above the 20 tok/s bar, so the"
            " service keeps one PyTorch code path for MPS (local) and CUDA (L4)."
            if statistics.median(t["hook"]) >= 20
            else f"Decision: PyTorch on MPS decodes at {statistics.median(t['hook']):.1f} tok/s with the hook, below the 20 tok/s bar; see the MLX row."
        ),
        "",
        f"Time to first token (PyTorch, prompt of the spike): {t['first_token_s'] * 1000:.0f} ms.",
        "",
        "Mid-stream weight change: the delta is off for tokens 0..{s1} and on from token {s} (a crude"
        " 'ocean' direction, mean difference of 6 vs 6 sentences, norm {a} x the layer's median residual norm = {n:.1f}).".format(
            s1=t["switch"] - 1, s=t["switch"], a=t["alpha"], n=t["delta_norm"]
        ),
        f"PyTorch: first token that differs from the unsteered greedy run is token {t['first_diff']}"
        + (" (the prefix is identical, so the change starts at the switch)." if t["first_diff"] is not None and t["first_diff"] >= t["switch"] else "."),
    ]
    if m:
        lines.append(
            f"MLX: first differing token is {m['first_diff']}; mlx-lm computes one token ahead, so a change lands one token after it is set."
        )
    lines += [
        "",
        "PyTorch text, unsteered: " + repr(t["base_text"][:400]),
        "",
        f"PyTorch text, steering on from token {t['switch']} (after the switch): " + repr(t["mid_text_after"][:300]),
        "",
    ]
    return "\n".join(lines)


def upsert_section(path: Path, section: str) -> None:
    text = path.read_text() if path.exists() else "# Results\n\nMeasured numbers only. Anything not measured says so.\n"
    pat = re.compile(r"^## Briefing speed\n.*?(?=^## |\Z)", re.S | re.M)
    if pat.search(text):
        text = pat.sub(lambda _: section + "\n", text)
    else:
        text = text.rstrip("\n") + "\n\n" + section + "\n"
    path.write_text(text)


def main() -> None:
    global LOAD_AT_START
    LOAD_AT_START = f"{os.getloadavg()[0]:.1f}"
    p = argparse.ArgumentParser()
    p.add_argument("--tokens", type=int, default=100)
    p.add_argument("--layer", type=int, default=None)
    p.add_argument("--alpha", type=float, default=0.5, help="delta norm as a fraction of the typical residual norm")
    p.add_argument("--repeats", type=int, default=5)
    p.add_argument("--runtime", choices=["torch", "both"], default="torch")
    p.add_argument("--results", type=Path, default=None, help="upsert the '## Briefing speed' section of this file")
    args = p.parse_args()

    t = run_torch(args)
    m = run_mlx(args, t["direction_np"], t["layer"]) if args.runtime == "both" else None
    out = report(args, t, m)
    print(out)
    print("\nPyTorch text, steering on throughout:", repr(t["full_text"][:400]))
    if m:
        print("MLX text after switch:", repr(m["mid_text_after"][:300]))
    if args.results:
        upsert_section(args.results, out)


if __name__ == "__main__":
    main()
