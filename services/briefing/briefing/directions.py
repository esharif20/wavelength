"""Build activation directions for the curated Concepts (offline, once per model).

    uv run --group build python -m briefing.directions --concepts ../../concepts/curated.json

Steps, each recorded in the output JSON so the choice can be checked:
1. Mean difference of residual activations over templated positive vs negative texts,
   at every candidate layer (one forward pass per text captures all layers).
2. Layer sweep: steer generation with each Concept at each candidate layer, up a short
   ladder of strengths until incoherent, keeping the best coherent shift; judge the shift with bge-small (the embedder's model, independent of
   the LM) as (E(steered+) - E(steered-)) . d_embed, where d_embed is the Concept's
   embedding-space direction. Incoherent samples score 0. Pick the best mean layer.
3. Orthogonalise the unit directions at that layer (Gram-Schmidt, curated.json order) so
   one Concept's spoke doesn't silently move another's.
4. Calibrate each Concept's max strength: the largest probe on a ladder where both signs
   stay coherent on every calibration prompt. Coherent = perplexity under the unsteered
   model <= PPL_RATIO x the unsteered text's (prompt-conditioned), and distinct-bigram ratio >= MIN_DISTINCT2
   (repetition has low perplexity, so perplexity alone misses it).
5. norm_cap = the largest single calibrated strength; check all Concepts at +1 together.

Writes concepts/vectors/{id}.act.{tag}.L{layer}.f32 (float32 LE, unit, orthogonalised)
and briefing/data/act.{tag}.json (layer, strengths, evidence).
"""

from __future__ import annotations

import argparse
import json
import math
import time
from pathlib import Path

import numpy as np
import torch
from transformers import AutoModelForCausalLM, AutoTokenizer

from .prompt import build_messages, load_fixture, render
from .steering import SteeringHook, decoder_layers, generate, layer_means, pick_device, typical_norm

# Set by reading a full ladder (practical, L14, 2026-12-02): text stayed fluent up to a
# ratio of 5.4 (strength 0.5) and broke into fragments or left the topic at 10.6 (0.65).
# Conditional perplexity rises with any style shift, so the gate sits between the two.
PPL_RATIO = 7.0
MIN_DISTINCT2 = 0.5
SWEEP_FRACS = (0.3, 0.4, 0.5, 0.6, 0.7)
SWEEP_LADDER = (0.15, 0.3, 0.45, 0.6)  # fractions of the layer's median residual norm
LADDER = (0.2, 0.35, 0.5, 0.65, 0.8, 1.0, 1.2)
GEN_TOKENS = 48

# Two framings: the text as the model's own reply (the position steering acts on during a
# Briefing) and as a quoted item. Template tokens are identical across sides and cancel.
TEMPLATES = (
    lambda t: [{"role": "user", "content": "Write one line for today's briefing."}, {"role": "assistant", "content": t}],
    lambda t: [{"role": "user", "content": f"Summarise this item for an engineer: {t}"}],
)


def templated(tok, texts: list[str]) -> list[str]:
    out = []
    for t in texts:
        for f in TEMPLATES:
            msgs = f(t)
            out.append(tok.apply_chat_template(msgs, tokenize=False, add_generation_prompt=msgs[-1]["role"] == "user"))
    return out


def calibration_prompts(tok) -> list[str]:
    sub_text, deliveries = load_fixture()
    return [
        render(tok, build_messages(sub_text, deliveries[:3])),
        render(tok, build_messages(None, deliveries[2:])),
    ]


def distinct2(ids: list[int]) -> float:
    pairs = list(zip(ids, ids[1:]))
    return len(set(pairs)) / len(pairs) if pairs else 1.0


@torch.inference_mode()
def perplexity(model, prompt_ids: torch.Tensor, gen_ids: list[int]) -> float:
    full = torch.cat([prompt_ids, torch.tensor([gen_ids], device=prompt_ids.device)], dim=1)
    logits = model(input_ids=full).logits[0, prompt_ids.shape[1] - 1 : -1].float()
    nll = torch.nn.functional.cross_entropy(logits, torch.tensor(gen_ids, device=logits.device))
    return math.exp(float(nll))


class Judge:
    def __init__(self, concepts: list[dict]):
        from sentence_transformers import SentenceTransformer

        self.st = SentenceTransformer("BAAI/bge-small-en-v1.5", device="cpu")
        self.dirs = {}
        for c in concepts:
            p = self.st.encode(c["positives"], normalize_embeddings=True).mean(0)
            n = self.st.encode(c["negatives"], normalize_embeddings=True).mean(0)
            d = p - n
            self.dirs[c["id"]] = d / np.linalg.norm(d)

    def shift(self, cid: str, text_pos: str, text_neg: str) -> float:
        e = self.st.encode([text_pos, text_neg], normalize_embeddings=True)
        return float((e[0] - e[1]) @ self.dirs[cid])


class Runner:
    """Greedy generation for several deltas x all calibration prompts in one batch.

    The hook's delta has shape [rows, 1, hidden], so each row gets its own steering;
    decode is memory-bound, so a batch of 4-8 rows costs about the same as one.
    """

    def __init__(self, model, tok, device, prompts: list[str]):
        self.model, self.tok, self.device = model, tok, device
        tok.padding_side = "left"
        if tok.pad_token is None:
            tok.pad_token = tok.eos_token
        self.prompts = prompts
        self.prompt_ids = [tok(p, return_tensors="pt").input_ids.to(device) for p in prompts]
        self.stop_ids = {tok.eos_token_id, tok.pad_token_id, tok.convert_tokens_to_ids("<|im_end|>")}
        self.base = [(g, perplexity(model, ids, g)) for g, ids in zip(self._generate(None, [None]), self.prompt_ids)]

    @torch.inference_mode()
    def _generate(self, layer: int | None, deltas: list[torch.Tensor | None]) -> list[list[int]]:
        n_p = len(self.prompts)
        enc = self.tok(self.prompts * len(deltas), return_tensors="pt", padding=True).to(self.device)
        hook = SteeringHook(decoder_layers(self.model)[layer]) if layer is not None else None
        if hook is not None:
            hidden = next(d for d in deltas if d is not None).shape[-1]
            zero = torch.zeros(hidden, device=self.device, dtype=self.model.dtype)
            rows = [d if d is not None else zero for d in deltas for _ in range(n_p)]
            hook.delta = torch.stack(rows)[:, None, :]
        try:
            out = self.model.generate(**enc, max_new_tokens=GEN_TOKENS, do_sample=False, pad_token_id=self.tok.pad_token_id)
        finally:
            if hook is not None:
                hook.remove()
        res = []
        for row in out[:, enc.input_ids.shape[1]:].tolist():
            cut = next((i for i, t in enumerate(row) if t in self.stop_ids), len(row))
            res.append(row[:cut] or row[:1])
        return res

    def sample_many(self, layer: int, deltas: list[torch.Tensor]) -> list[list[dict]]:
        """For each delta, one result per calibration prompt."""
        gens = self._generate(layer, deltas)
        n_p = len(self.prompts)
        out = []
        for k in range(len(deltas)):
            per = []
            for j in range(n_p):
                g = gens[k * n_p + j]
                ppl_ratio = perplexity(self.model, self.prompt_ids[j], g) / self.base[j][1]
                d2 = distinct2(g)
                per.append({
                    "text": self.tok.decode(g, skip_special_tokens=True),
                    "ppl_ratio": ppl_ratio,
                    "distinct2": d2,
                    "coherent": ppl_ratio <= PPL_RATIO and d2 >= MIN_DISTINCT2,
                })
            out.append(per)
        return out


def gram_schmidt(vs: list[torch.Tensor]) -> list[torch.Tensor]:
    out: list[torch.Tensor] = []
    for v in vs:
        u = v.clone()
        for b in out:
            u = u - (u @ b) * b
        out.append(u / u.norm())
    return out


def main() -> None:
    global PPL_RATIO
    ap = argparse.ArgumentParser()
    ap.add_argument("--concepts", type=Path, required=True, help="concepts/curated.json")
    ap.add_argument("--vectors-dir", type=Path, default=None, help="default: <concepts dir>/vectors")
    ap.add_argument("--model", default="Qwen/Qwen2.5-1.5B-Instruct")
    ap.add_argument("--tag", default="qwen2.5-1.5b")
    ap.add_argument("--ppl-ratio", type=float, default=PPL_RATIO)
    ap.add_argument("--layers", type=str, default=None, help="comma list; default from SWEEP_FRACS")
    args = ap.parse_args()
    PPL_RATIO = args.ppl_ratio
    t_start = time.time()

    concepts = json.loads(args.concepts.read_text())
    vectors_dir = args.vectors_dir or args.concepts.parent / "vectors"
    device = pick_device()
    dtype = torch.float16 if device != "cpu" else torch.float32
    tok = AutoTokenizer.from_pretrained(args.model)
    model = AutoModelForCausalLM.from_pretrained(args.model, dtype=dtype).to(device).eval()
    n_layers = len(decoder_layers(model))
    layers = [int(x) for x in args.layers.split(",")] if args.layers else sorted({round(n_layers * f) for f in SWEEP_FRACS})

    # 1. raw mean-difference directions at all candidate layers
    raw: dict[str, dict[int, torch.Tensor]] = {}
    for c in concepts:
        mp = layer_means(model, tok, templated(tok, c["positives"]), layers, device)
        mn = layer_means(model, tok, templated(tok, c["negatives"]), layers, device)
        raw[c["id"]] = {L: (mp[L] - mn[L]) for L in layers}
        print(f"directions {c['id']}", flush=True)
    all_texts = templated(tok, [t for c in concepts for t in c["positives"][:3] + c["negatives"][:3]])
    resid = {L: typical_norm(model, tok, all_texts, L, device) for L in layers}

    judge = Judge(concepts)
    runner = Runner(model, tok, device, calibration_prompts(tok))

    def probe(L: int, cid: str, u: torch.Tensor, strength: float) -> dict:
        d = (u * strength * resid[L]).to(device=device, dtype=dtype)
        pos, neg = runner.sample_many(L, [d, -d])
        shifts = [judge.shift(cid, p["text"], n["text"]) for p, n in zip(pos, neg)]
        coherent = all(s["coherent"] for s in pos + neg)
        return {
            "strength": strength,
            "coherent": coherent,
            "shift": float(np.mean(shifts)),
            "max_ppl_ratio": max(s["ppl_ratio"] for s in pos + neg),
            "min_distinct2": min(s["distinct2"] for s in pos + neg),
            "sample_pos": pos[0]["text"][:300],
            "sample_neg": neg[0]["text"][:300],
        }

    # 2. layer sweep
    sweep = {}
    for L in layers:
        scores = {}
        for c in concepts:
            u = raw[c["id"]][L] / raw[c["id"]][L].norm()
            # Score each layer at its own best coherent strength: a fixed probe would favour
            # whichever layer tolerates that strength, not the one that steers best.
            best = 0.0
            for strength in SWEEP_LADDER:
                r = probe(L, c["id"], u, strength)
                if not r["coherent"]:
                    break
                best = max(best, r["shift"])
            scores[c["id"]] = best
        sweep[L] = {"mean_shift": float(np.mean(list(scores.values()))), "per_concept": scores, "resid_norm": resid[L]}
        print(f"sweep L{L} mean_shift={sweep[L]['mean_shift']:.4f}", flush=True)
    layer = max(layers, key=lambda L: sweep[L]["mean_shift"])

    # 3. orthogonalise at the chosen layer
    units = [raw[c["id"]][layer] / raw[c["id"]][layer].norm() for c in concepts]
    cos = [[round(float(a @ b), 3) for b in units] for a in units]
    ortho = gram_schmidt(units)
    kept = [float(o @ u) for o, u in zip(ortho, units)]

    # 4. calibrate each Concept on the orthogonalised direction
    calib = {}
    for c, u in zip(concepts, ortho):
        ladder, best = [], None
        for s in LADDER:
            r = probe(layer, c["id"], u, s)
            ladder.append(r)
            if not r["coherent"]:
                break
            best = s
        if best is None:
            best = LADDER[0] / 2  # nothing on the ladder was coherent; keep the Concept weak, flagged below
        calib[c["id"]] = {
            "name": c["name"],
            "max_weight": c["max_weight"],
            "max_strength": best,
            "max_scale": best * resid[layer],
            "ladder": ladder,
            "below_ladder": best < LADDER[0],
            "cos_kept_after_orthogonalisation": kept[concepts.index(c)],
        }
        print(f"calibrate {c['id']} max_strength={best}", flush=True)

    # 5. norm cap and a combined check
    norm_cap = max(v["max_scale"] for v in calib.values())
    combined = sum(u * calib[c["id"]]["max_scale"] for c, u in zip(concepts, ortho))
    combined = combined * min(1.0, norm_cap / float(combined.norm()))
    comb = runner.sample_many(layer, [combined.to(device=device, dtype=dtype)])[0]

    vectors_dir.mkdir(parents=True, exist_ok=True)
    for c, u in zip(concepts, ortho):
        (vectors_dir / f"{c['id']}.act.{args.tag}.L{layer}.f32").write_bytes(u.numpy().astype("<f4").tobytes())
    out = {
        "model": args.model,
        "tag": args.tag,
        "layer": layer,
        "n_layers": n_layers,
        "hidden_size": int(ortho[0].numel()),
        "resid_norm": resid[layer],
        "norm_cap": norm_cap,
        "vector_file": "{id}.act." + args.tag + ".L" + str(layer) + ".f32",
        "order": [c["id"] for c in concepts],
        "concepts": calib,
        "method": {
            "ppl_ratio_max": PPL_RATIO,
            "min_distinct2": MIN_DISTINCT2,
            "sweep_ladder": SWEEP_LADDER,
            "ladder": LADDER,
            "gen_tokens": GEN_TOKENS,
            "decode": "greedy",
            "device": device,
            "seconds": round(time.time() - t_start),
        },
        "sweep": {str(k): v for k, v in sweep.items()},
        "cosine_before_orthogonalisation": cos,
        "combined_all_plus_one": [{k: v for k, v in s.items()} for s in comb],
        "baseline": [{"ppl": p, "text": tok.decode(g, skip_special_tokens=True)[:200]} for g, p in runner.base],
    }
    path = Path(__file__).parent / "data" / f"act.{args.tag}.json"
    path.write_text(json.dumps(out, indent=1) + "\n")
    print(f"layer {layer}; wrote {path} and {len(concepts)} vectors to {vectors_dir}")


if __name__ == "__main__":
    main()
