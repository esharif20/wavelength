"""content_hash -> vector cache. Bounded LRU, pre-seeded from snapshot/vectors.f32."""
import json
from collections import OrderedDict
from pathlib import Path

import numpy as np

from model import DIM


class VectorCache:
    def __init__(self, max_items: int = 200_000) -> None:
        self._d: OrderedDict[str, np.ndarray] = OrderedDict()
        self._max = max_items

    def get(self, key: str) -> np.ndarray | None:
        v = self._d.get(key)
        if v is not None:
            self._d.move_to_end(key)
        return v

    def put(self, key: str, vec: np.ndarray) -> None:
        self._d[key] = vec
        self._d.move_to_end(key)
        while len(self._d) > self._max:
            self._d.popitem(last=False)

    def __len__(self) -> int:
        return len(self._d)


def seed_from_snapshot(cache: VectorCache, snapshot_dir: Path) -> int:
    """Loads snapshot/vectors.f32 with snapshot/vectors.ids.json ([{"event_id","content_hash"}, ...],
    same row order). Returns rows loaded; 0 if the snapshot is absent."""
    f32, ids = snapshot_dir / "vectors.f32", snapshot_dir / "vectors.ids.json"
    if not (f32.exists() and ids.exists()):
        return 0
    rows = json.loads(ids.read_text())
    mat = np.fromfile(f32, dtype="<f4").reshape(-1, DIM)
    if len(rows) != len(mat):
        raise ValueError(f"snapshot mismatch: {len(rows)} ids, {len(mat)} vectors")
    for row, vec in zip(rows, mat):
        cache.put(row["content_hash"], vec)
    return len(rows)
