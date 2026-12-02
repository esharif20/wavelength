"""Builds radars/vectors/{radar}/{concept}.embed.f32 from radars/{radar}.json.

Why a separate script: lab/concepts.py is fixed to concepts/curated.json. This one
reuses the same lab encoder and direction() so vectors are byte-compatible.
Run: cd lab && uv run python ../radars/build_vectors.py tech
"""
import json
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
sys.path.insert(0, str(ROOT / "lab"))
from embedder_model import encode  # noqa: E402
from steering import direction  # noqa: E402


def main() -> None:
    radar = sys.argv[1] if len(sys.argv) > 1 else "tech"
    spec = json.loads((ROOT / "radars" / f"{radar}.json").read_text())
    out = ROOT / "radars" / "vectors" / radar
    out.mkdir(parents=True, exist_ok=True)
    for c in spec["concepts"]:
        d = direction(encode(c["positives"]), encode(c["negatives"]))
        d.astype("<f4").tofile(out / f"{c['id']}.embed.f32")
    print(f"wrote {len(spec['concepts'])} directions to {out}")


if __name__ == "__main__":
    main()
