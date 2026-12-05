"""bge-small-en-v1.5 wrapper. Vectors are unit-normalised float32, no query prefix.

Runs BAAI's own ONNX export on onnxruntime, not torch, and repeats what the sentence-transformers model did: strip,
tokenise to at most 512 tokens, take the CLS token, L2-normalise. Same vectors (tests/test_parity.py); a cold start
skips the torch import.
"""
import math
import os
from pathlib import Path

import numpy as np

MODEL_NAME = "BAAI/bge-small-en-v1.5"
MODEL_ID = "bge-small-en-v1.5"
DIM = 384
REVISION = "5c38ec7c405ec4b44b94cc5a9bb96e735b38267a"  # the Hugging Face commit the image bakes
FILES = ("onnx/model.onnx", "tokenizer.json")
MAX_TOKENS = 512
BATCH = 32


def model_files() -> list[str]:
    """Local paths of FILES; downloads them unless HF_HUB_OFFLINE=1 (set in the image, which bakes them)."""
    from huggingface_hub import hf_hub_download
    return [hf_hub_download(MODEL_NAME, f, revision=REVISION) for f in FILES]


def cpus() -> int:
    """CPUs this process may use: affinity capped by the cgroup CPU quota. onnxruntime counts the host's cores instead,
    and with 8 threads on one CPU's worth of quota it embedded 2-2.5x slower."""
    n = len(os.sched_getaffinity(0)) if hasattr(os, "sched_getaffinity") else os.cpu_count() or 1
    try:
        quota, period = Path("/sys/fs/cgroup/cpu.max").read_text().split()  # cgroup v2
    except OSError:
        try:  # cgroup v1
            quota, period = (Path(f"/sys/fs/cgroup/cpu/cpu.cfs_{f}_us").read_text().strip() for f in ("quota", "period"))
        except OSError:
            return n
    if quota in ("max", "-1"):
        return n
    return min(n, max(1, math.ceil(int(quota) / int(period))))


class Model:
    def __init__(self) -> None:
        import onnxruntime as ort
        from tokenizers import Tokenizer
        onnx_path, tokenizer_path = model_files()
        so = ort.SessionOptions()
        so.graph_optimization_level = ort.GraphOptimizationLevel.ORT_ENABLE_ALL
        so.intra_op_num_threads = cpus()
        self._session = ort.InferenceSession(onnx_path, so, providers=["CPUExecutionProvider"])
        self._inputs = [i.name for i in self._session.get_inputs()]
        self._tok = Tokenizer.from_file(tokenizer_path)
        self._tok.enable_truncation(MAX_TOKENS)
        self._tok.enable_padding(pad_id=0, pad_token="[PAD]")

    def encode(self, texts: list[str]) -> np.ndarray:
        out = np.empty((len(texts), DIM), dtype=np.float32)
        # Longest first, as sentence-transformers does, so each batch pads to similar lengths.
        order = sorted(range(len(texts)), key=lambda i: -len(texts[i]))
        for start in range(0, len(order), BATCH):
            idx = order[start:start + BATCH]
            enc = self._tok.encode_batch([texts[i].strip() for i in idx])
            feed = {"input_ids": [e.ids for e in enc], "attention_mask": [e.attention_mask for e in enc],
                    "token_type_ids": [e.type_ids for e in enc]}
            hidden = self._session.run(None, {k: np.asarray(feed[k], dtype=np.int64) for k in self._inputs})[0]
            cls = hidden[:, 0]
            out[idx] = cls / np.linalg.norm(cls, axis=1, keepdims=True)
        return out
