import base64
import json

import numpy as np
import pytest
from fastapi.testclient import TestClient

from app import create_app
from cache import VectorCache, seed_from_snapshot
from model import DIM


class FakeModel:
    """Deterministic unit vectors from the text, and a call counter."""
    def __init__(self):
        self.calls = 0

    def encode(self, texts):
        self.calls += len(texts)
        out = []
        for t in texts:
            rng = np.random.default_rng(abs(hash(t)) % (2**32))
            v = rng.normal(size=DIM).astype(np.float32)
            out.append(v / np.linalg.norm(v))
        return np.array(out)


class FakePublisher:
    def __init__(self, fail=False):
        self.events, self.fail = [], fail

    def publish(self, event):
        if self.fail:
            raise RuntimeError("down")
        self.events.append(event)


def event(i=1, **kw):
    e = {"event_id": f"e{i}", "source": "hn", "source_id": str(i), "url": "http://x", "title": f"title {i}",
         "text": "body", "published_at": "2026-12-01T00:00:00Z", "content_hash": f"h{i}",
         "trace": {"published_at": "2026-12-01T00:00:00.000000Z"}}
    e.update(kw)
    return e


def push_body(e):
    return {"message": {"data": base64.b64encode(json.dumps(e).encode()).decode(), "messageId": "1"}, "subscription": "s"}


@pytest.fixture
def setup(tmp_path):
    m, p = FakeModel(), FakePublisher()
    app = create_app(model=m, publisher=p, cache=VectorCache(), snapshot_dir=str(tmp_path))
    return TestClient(app), m, p


def test_healthz(setup):
    assert setup[0].get("/healthz").json() == {"ok": True}


def test_embed_endpoint(setup):
    c, _, _ = setup
    r = c.post("/embed", json={"texts": ["a", "b"]}).json()
    assert r["model"] == "bge-small-en-v1.5" and r["dim"] == 384 and len(r["vectors"]) == 2
    assert abs(np.linalg.norm(r["vectors"][0]) - 1) < 1e-5
    assert c.post("/embed", json={"texts": []}).status_code == 400


def test_push_publishes_embedded_event(setup):
    c, _, p = setup
    assert c.post("/push", json=push_body(event())).status_code == 200
    out = p.events[0]
    assert len(out["vector"]) == 384 and out["embed_model"] == "bge-small-en-v1.5"
    assert out["trace"]["published_at"] and out["trace"]["embedded_at"].endswith("Z")


def test_cache_hit_skips_model_and_redelivery_is_idempotent(setup):
    c, m, p = setup
    c.post("/push", json=push_body(event()))
    c.post("/push", json=push_body(event()))
    assert m.calls == 1
    assert p.events[0]["vector"] == p.events[1]["vector"]


def test_bad_message_is_acked_not_retried(setup):
    c, _, p = setup
    assert c.post("/push", json={"message": {"data": "not-base64!!"}}).status_code == 200
    assert c.post("/push", json=push_body({"event_id": "x"})).status_code == 200
    assert p.events == []


def test_publish_failure_is_5xx(tmp_path):
    app = create_app(model=FakeModel(), publisher=FakePublisher(fail=True), cache=VectorCache(), snapshot_dir=str(tmp_path))
    assert TestClient(app).post("/push", json=push_body(event())).status_code == 503


def test_cache_preseeded_from_snapshot(tmp_path):
    vecs = FakeModel().encode(["x", "y"])
    vecs.astype("<f4").tofile(tmp_path / "vectors.f32")
    (tmp_path / "vectors.ids.json").write_text(json.dumps(
        [{"event_id": "e1", "content_hash": "h1"}, {"event_id": "e2", "content_hash": "h2"}]))
    cache = VectorCache()
    assert seed_from_snapshot(cache, tmp_path) == 2
    m, p = FakeModel(), FakePublisher()
    c = TestClient(create_app(model=m, publisher=p, cache=cache, snapshot_dir=str(tmp_path)))
    c.post("/push", json=push_body(event(1)))
    assert m.calls == 0
    assert np.allclose(p.events[0]["vector"], vecs[0], atol=1e-6)


@pytest.mark.slow
def test_real_model_unit_norm_and_similarity():
    from model import Model
    v = Model().encode(["quantizing llms on a laptop", "running quantized language models locally", "medieval pottery"])
    assert v.shape == (3, 384) and abs(np.linalg.norm(v[0]) - 1) < 1e-5
    assert v[0] @ v[1] > v[0] @ v[2]
