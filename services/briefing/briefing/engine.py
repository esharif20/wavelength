"""The model, its steering hook, and one decode loop per stream.

One model and one hook are shared; streams interleave token by token under a lock held
only for the forward pass. Each stream's delta is set on the hook inside that lock, so
no stream ever runs with another stream's weights.
"""

from __future__ import annotations

import json
import os
import threading
import time
from dataclasses import dataclass
from pathlib import Path
from typing import Callable

import numpy as np
import torch

from .prompt import render
from .steering import (
    ConceptDirection,
    DecodeStats,
    SamplingConfig,
    SteeringHook,
    StreamSteering,
    decoder_layers,
    generate,
    pick_device,
)

DATA = Path(__file__).parent / "data"


def default_concepts_dir() -> Path:
    env = os.environ.get("CONCEPTS_DIR")
    if env:
        return Path(env)
    repo = Path(__file__).resolve().parents[3] / "concepts"  # services/briefing/briefing -> repo root
    return repo if repo.exists() else Path("/app/concepts")


@dataclass
class StreamResult:
    text: str
    tokens: int
    stats: DecodeStats
    stopped: str  # "eos" | "max_tokens" | "client" | "budget"
    wall_s: float


class Engine:
    def __init__(self, model, tok, layer: int, concepts: dict[str, ConceptDirection], norm_cap: float, sampling: SamplingConfig):
        self.model, self.tok, self.layer = model, tok, layer
        self.concepts, self.norm_cap, self.sampling = concepts, norm_cap, sampling
        self.device = next(model.parameters()).device
        self.hook = SteeringHook(decoder_layers(model)[layer])
        self.lock = threading.Lock()
        eos = {tok.eos_token_id}
        im_end = tok.convert_tokens_to_ids("<|im_end|>") if "<|im_end|>" in tok.get_vocab() else None
        if im_end is not None:
            eos.add(im_end)
        self.eos = {e for e in eos if e is not None}

    @classmethod
    def from_files(cls, calibration: Path, concepts_dir: Path, model_name: str | None = None) -> "Engine":
        from transformers import AutoModelForCausalLM, AutoTokenizer

        cal = json.loads(calibration.read_text())
        model_name = model_name or cal["model"]
        device = pick_device()
        dtype = {"cuda": torch.bfloat16, "mps": torch.float16}.get(device, torch.float32)
        tok = AutoTokenizer.from_pretrained(model_name)
        # Read the weights whole instead of memory-mapping them. On Cloud Run they sit on a GCS
        # FUSE mount (HF_HOME=/models): mapped, they were fetched by page faults during .to(device)
        # at ~35 MB/s, 76-92 s of every cold start; one sequential read per file streams at disk
        # speed. BRIEFING_MMAP=1 restores mapping for a local cache on a fast disk.
        mmap = os.environ.get("BRIEFING_MMAP") == "1"
        model = AutoModelForCausalLM.from_pretrained(model_name, dtype=dtype, disable_mmap=not mmap).to(device).eval()
        concepts = {}
        for cid in cal["order"]:
            c = cal["concepts"][cid]
            raw = np.frombuffer((concepts_dir / "vectors" / cal["vector_file"].format(id=cid)).read_bytes(), dtype="<f4")
            concepts[cid] = ConceptDirection(cid, torch.from_numpy(raw.copy()).to(device=device, dtype=dtype), c["max_scale"], c["max_weight"])
        sampling = SamplingConfig(
            temperature=float(os.environ.get("BRIEFING_TEMPERATURE", "0.7")),
            top_p=float(os.environ.get("BRIEFING_TOP_P", "0.9")),
            repetition_penalty=float(os.environ.get("BRIEFING_REPETITION_PENALTY", "1.1")),
        )
        return cls(model, tok, cal["layer"], concepts, cal["norm_cap"], sampling)

    @classmethod
    def from_env(cls) -> "Engine":
        tag = os.environ.get("BRIEFING_TAG", "qwen2.5-1.5b")
        return cls.from_files(DATA / f"act.{tag}.json", default_concepts_dir(), os.environ.get("BRIEFING_MODEL"))

    def new_steering(self) -> StreamSteering:
        return StreamSteering(self.concepts, self.norm_cap)

    def run(
        self,
        messages: list[dict],
        steering: StreamSteering,
        max_tokens: int,
        emit: Callable[[dict], None],
        stop: threading.Event,
        budget_s: float,
        seed: int | None = None,
    ) -> StreamResult:
        """Blocking decode loop; call from a worker thread. emit() gets protocol frames."""
        t0 = time.perf_counter()
        ids = self.tok(render(self.tok, messages), return_tensors="pt").input_ids.to(self.device)
        stats = DecodeStats()
        sampling = SamplingConfig(**{**self.sampling.__dict__, "seed": seed})

        def delta_fn(i: int):
            delta, applied = steering.step()
            if applied:
                emit({"type": "weights_applied", "at_token": i})
            return delta

        out: list[int] = []
        sent = ""
        stopped = "max_tokens"
        for i, t in enumerate(
            generate(self.model, self.hook, ids, max_tokens, delta_fn=delta_fn, sampling=sampling, eos_ids=self.eos,
                     stats=stats, before_step=self.lock.acquire, after_step=self.lock.release)
        ):
            if t in self.eos:
                stopped = "eos"
                break
            out.append(t)
            text = self.tok.decode(out, skip_special_tokens=True)
            # Hold back a trailing partial UTF-8 sequence until the next token completes it.
            if not text.endswith("�") and len(text) > len(sent):
                emit({"type": "token", "text": text[len(sent):], "i": i})
                sent = text
            if stop.is_set():
                stopped = "client"
                break
            if time.perf_counter() - t0 >= budget_s:
                stopped = "budget"
                break
        return StreamResult(self.tok.decode(out, skip_special_tokens=True), len(out), stats, stopped, time.perf_counter() - t0)
