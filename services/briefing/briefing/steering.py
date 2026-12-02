"""Activation steering for a causal LM: one forward hook at one decoder layer.

The hook adds a delta vector to the residual stream output of the chosen layer.
The delta is read from `hook.delta` at every forward call, and the decode loop
sets it right before each step from the stream's own tensor, so two streams
sharing one model never see each other's weights. Changing a stream's weights
between tokens takes effect from the next token; the KV cache keeps the prefix
as it was written.
"""

from __future__ import annotations

import threading
import time
from dataclasses import dataclass
from typing import Callable, Iterator

import torch


def pick_device() -> str:
    if torch.cuda.is_available():
        return "cuda"
    if torch.backends.mps.is_available():
        return "mps"
    return "cpu"


def decoder_layers(model) -> torch.nn.ModuleList:
    """Return the list of decoder blocks for Llama/Qwen-style and GPT-2 models."""
    inner = getattr(model, "model", None)
    if inner is not None and hasattr(inner, "layers"):
        return inner.layers
    tr = getattr(model, "transformer", None)
    if tr is not None and hasattr(tr, "h"):
        return tr.h
    raise ValueError(f"unknown decoder layout for {type(model).__name__}")


class SteeringHook:
    """Adds `self.delta` (shape [hidden]) to a decoder layer's hidden-state output."""

    def __init__(self, layer: torch.nn.Module):
        self.delta: torch.Tensor | None = None
        self.handle = layer.register_forward_hook(self._hook)

    def _hook(self, module, inputs, output):
        if self.delta is None:
            return output
        # Decoder layers return a tensor in recent transformers and a tuple in older ones.
        if isinstance(output, tuple):
            return (output[0] + self.delta,) + tuple(output[1:])
        return output + self.delta

    def remove(self) -> None:
        self.handle.remove()


@dataclass
class DecodeStats:
    tokens: int = 0
    first_token_s: float = 0.0
    decode_s: float = 0.0  # time for tokens 2..n, excludes prefill

    @property
    def tok_per_s(self) -> float:
        return (self.tokens - 1) / self.decode_s if self.tokens > 1 and self.decode_s > 0 else 0.0


@dataclass
class SamplingConfig:
    temperature: float = 0.0  # 0 means greedy
    top_p: float = 0.9
    repetition_penalty: float = 1.0
    seed: int | None = None


def _sample(logits: torch.Tensor, generated: list[int], cfg: SamplingConfig, gen: torch.Generator | None) -> int:
    logits = logits.float()
    if cfg.repetition_penalty != 1.0 and generated:
        idx = torch.tensor(sorted(set(generated)), device=logits.device)
        vals = logits[idx]
        logits[idx] = torch.where(vals > 0, vals / cfg.repetition_penalty, vals * cfg.repetition_penalty)
    if cfg.temperature <= 0:
        return int(torch.argmax(logits).item())
    probs = torch.softmax(logits / cfg.temperature, dim=-1)
    sorted_p, sorted_i = torch.sort(probs, descending=True)
    keep = torch.cumsum(sorted_p, dim=-1) - sorted_p < cfg.top_p
    sorted_p = sorted_p * keep
    sorted_p = sorted_p / sorted_p.sum()
    # Sample on CPU: torch.multinomial with a CPU generator is deterministic across devices.
    choice = torch.multinomial(sorted_p.cpu(), 1, generator=gen)
    return int(sorted_i[choice.to(sorted_i.device)].item())


def generate(
    model,
    hook: SteeringHook | None,
    input_ids: torch.Tensor,
    max_tokens: int,
    delta_fn: Callable[[int], torch.Tensor | None] = lambda i: None,
    sampling: SamplingConfig | None = None,
    eos_ids: set[int] | None = None,
    stats: DecodeStats | None = None,
    before_step: Callable[[], None] | None = None,
    after_step: Callable[[], None] | None = None,
) -> Iterator[int]:
    """Yield token ids one at a time.

    delta_fn(i) is called before producing token i and returns the steering delta
    for that step (or None). before_step/after_step bracket each forward call so a
    caller can hold a model lock only while the model runs.
    """
    from transformers import DynamicCache

    sampling = sampling or SamplingConfig()
    gen = None
    if sampling.seed is not None:
        gen = torch.Generator().manual_seed(sampling.seed)
    eos_ids = eos_ids or set()
    stats = stats if stats is not None else DecodeStats()
    cache = DynamicCache()
    step_input = input_ids
    generated: list[int] = []
    t0 = time.perf_counter()
    t_first = None
    for i in range(max_tokens):
        if before_step:
            before_step()
        try:
            if hook is not None:
                hook.delta = delta_fn(i)
            with torch.inference_mode():
                out = model(input_ids=step_input, past_key_values=cache, use_cache=True)
            if hook is not None:
                hook.delta = None
            tok = _sample(out.logits[0, -1, :], generated, sampling, gen)  # .item() syncs the device
        finally:
            if after_step:
                after_step()
        now = time.perf_counter()
        if t_first is None:
            t_first = now
            stats.first_token_s = now - t0
        stats.tokens = i + 1
        stats.decode_s = now - t_first
        generated.append(tok)
        yield tok
        if tok in eos_ids:
            return
        step_input = torch.tensor([[tok]], device=input_ids.device)


@torch.inference_mode()
def layer_means(model, tok, texts: list[str], layers: list[int], device: str) -> dict[int, torch.Tensor]:
    """Mean over texts of the mean-over-tokens residual output at each layer (float32, CPU).

    Position 0 is skipped: Qwen-style models put a massive-norm "attention sink" activation
    on the first token, which would otherwise dominate every mean and every difference.
    """
    blocks = decoder_layers(model)
    sums: dict[int, torch.Tensor] = {}
    captured: dict[int, torch.Tensor] = {}
    handles = []
    for L in layers:
        def mk(L):
            def h(m, i, o):
                x = o[0] if isinstance(o, tuple) else o
                captured[L] = x[0, 1:].float().mean(dim=0) if x.shape[1] > 1 else x[0].float().mean(dim=0)
            return h
        handles.append(blocks[L].register_forward_hook(mk(L)))
    try:
        for t in texts:
            ids = tok(t, return_tensors="pt").input_ids.to(device)
            model(input_ids=ids)
            for L in layers:
                v = captured[L].cpu()
                sums[L] = v if L not in sums else sums[L] + v
    finally:
        for h in handles:
            h.remove()
    return {L: s / len(texts) for L, s in sums.items()}


@torch.inference_mode()
def typical_norm(model, tok, texts: list[str], layer: int, device: str) -> float:
    """Median L2 norm of the residual at `layer` over all non-first tokens of `texts`."""
    norms: list[torch.Tensor] = []
    blk = decoder_layers(model)[layer]

    def h(m, i, o):
        x = o[0] if isinstance(o, tuple) else o
        norms.append(x[0, 1:].float().norm(dim=-1).cpu())

    handle = blk.register_forward_hook(h)
    try:
        for t in texts:
            model(input_ids=tok(t, return_tensors="pt").input_ids.to(device))
    finally:
        handle.remove()
    return float(torch.cat(norms).median())


@dataclass
class ConceptDirection:
    id: str
    direction: torch.Tensor  # unit vector [hidden], already orthogonalised against earlier Concepts
    max_scale: float  # delta norm at full weight, calibrated so text stays coherent
    max_weight: float  # the Concept's weight bound on the subscription scale (curated.json)


class StreamSteering:
    """One stream's weights and the delta they produce.

    Weights arrive on the subscription scale (each in [-max_weight, +max_weight], the same
    numbers the spider control edits), so w / max_weight in [-1, 1] maps to the calibrated
    activation strength. The total delta norm is capped because orthogonal Concepts at full
    weight still add up to more than any single calibrated maximum.

    request() is called from the WebSocket side; step() from the decode thread before each
    token. A pending change is applied once, at a token boundary, and step() reports it.
    """

    def __init__(self, concepts: dict[str, ConceptDirection], norm_cap: float):
        self.concepts = concepts
        self.norm_cap = norm_cap
        self.weights: dict[str, float] = {}
        self._delta: torch.Tensor | None = None
        self._pending: dict[str, float] | None = None
        self._lock = threading.Lock()

    def set_now(self, weights: dict[str, float]) -> None:
        with self._lock:
            self._apply(weights)

    def request(self, weights: dict[str, float]) -> None:
        with self._lock:
            self._pending = dict(weights)

    def step(self) -> tuple[torch.Tensor | None, bool]:
        with self._lock:
            pending, self._pending = self._pending, None
            if pending is not None:
                self._apply(pending)
            return self._delta, pending is not None

    @property
    def delta(self) -> torch.Tensor | None:
        return self._delta

    def _apply(self, weights: dict[str, float]) -> None:
        clean: dict[str, float] = {}
        for cid, w in weights.items():
            c = self.concepts.get(cid)
            if c is None or c.max_weight <= 0:
                continue
            clean[cid] = max(-1.0, min(1.0, float(w) / c.max_weight))
        self.weights = clean
        delta = None
        for cid, w in clean.items():
            if w == 0:
                continue
            c = self.concepts[cid]
            term = c.direction * (w * c.max_scale)
            delta = term if delta is None else delta + term
        if delta is not None:
            n = float(delta.float().norm())
            if n > self.norm_cap:
                delta = delta * (self.norm_cap / n)
        self._delta = delta
