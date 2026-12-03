import threading

import pytest
import torch

from briefing.guard import Limits
from briefing.steering import ConceptDirection, StreamSteering

from .conftest import collect, tokens

START = {"type": "start", "sub_id": "sub-alice", "weights": {}, "max_tokens": 40}


def run_solo(client, weights, user="alice", sub="sub-alice", max_tokens=40):
    with client.websocket_connect(f"/ws?dev_user={user}") as ws:
        ws.send_json({**START, "sub_id": sub, "weights": weights, "max_tokens": max_tokens})
        return collect(ws)


def test_healthz(make_client):
    assert make_client().get("/healthz").json() == {"ok": True}


def test_protocol_frames(make_client):
    frames = run_solo(make_client(), {})
    assert frames[0]["type"] == "budget" and frames[0]["remaining_s"] > 0
    toks = [f for f in frames if f["type"] == "token"]
    assert toks and [f["i"] for f in toks] == sorted(f["i"] for f in toks)
    done = next(f for f in frames if f["type"] == "done")
    assert 0 < done["tokens"] <= 40 and done["tok_per_s"] >= 0
    assert frames[-1]["type"] == "budget"


def test_steering_changes_output(make_client):
    client = make_client()
    plain = tokens(run_solo(client, {}))
    steered = tokens(run_solo(client, {"a": 0.6}))
    assert plain != steered, "the test direction must move greedy decoding, or the other tests prove nothing"


def test_weights_mid_stream_apply_from_next_token(make_client):
    client = make_client()
    plain = tokens(run_solo(client, {}, max_tokens=200))
    with client.websocket_connect("/ws?dev_user=alice") as ws:
        ws.send_json({**START, "max_tokens": 200})
        sent = []

        def on_token(f):
            if not sent and f["i"] >= 2:
                ws.send_json({"type": "weights", "weights": {"a": 0.6}})
                sent.append(f["i"])

        frames = collect(ws, on_token)
    applied = [f for f in frames if f["type"] == "weights_applied"]
    assert len(applied) == 1
    at = applied[0]["at_token"]
    assert at > sent[0]
    got = tokens(frames)
    assert {i: t for i, t in got.items() if i < at} == {i: t for i, t in plain.items() if i < at}
    assert any(got.get(i) != plain.get(i) for i in range(at, 200)), "steering must change text after at_token"
    # the frame is sent before the first token it affects
    idx_applied = frames.index(applied[0])
    first_after = next(k for k, f in enumerate(frames) if f["type"] == "token" and f["i"] >= at)
    assert idx_applied < first_after


def test_per_stream_isolation(make_client):
    client = make_client()
    solo_a = tokens(run_solo(client, {"a": 0.6}, max_tokens=60))
    solo_b = tokens(run_solo(client, {"a": -0.6, "b": 0.6}, max_tokens=60))
    assert solo_a != solo_b
    results = {}

    def run(name, w):
        results[name] = tokens(run_solo(client, w, max_tokens=60))

    ts = [threading.Thread(target=run, args=("a", {"a": 0.6})), threading.Thread(target=run, args=("b", {"a": -0.6, "b": 0.6}))]
    for t in ts:
        t.start()
    for t in ts:
        t.join()
    assert results["a"] == solo_a
    assert results["b"] == solo_b


def test_stop_ends_early(make_client):
    with make_client().websocket_connect("/ws?dev_user=alice") as ws:
        ws.send_json({**START, "max_tokens": 400})
        ws.receive_json()  # budget
        ws.send_json({"type": "stop"})
        frames = collect(ws)
    done = next(f for f in frames if f["type"] == "done")
    assert done["tokens"] < 400


def test_budget_exhausted_sends_cached_text(make_client, store):
    store.put_cached_briefing("sub-alice", "yesterday's briefing", {})
    client = make_client(limits=Limits(day_s=60))
    import briefing.guard as g

    day, month = g.GpuGuard(store, Limits())._keys()
    store.usage[day] = 60.0
    with client.websocket_connect("/ws?dev_user=alice") as ws:
        ws.send_json(START)
        f = ws.receive_json()
    assert f == {"type": "error", "code": "budget_exhausted", "message": f["message"], "text": "yesterday's briefing"}


def test_usage_is_recorded(make_client, store):
    run_solo(make_client(), {})
    assert store.usage and all(v > 0 for v in store.usage.values())


def test_visitor_daily_limit(make_client):
    client = make_client(limits=Limits(visitor_per_day=2))
    for _ in range(2):
        frames = run_solo(client, {}, user="", sub="sub-sandbox", max_tokens=2)
        assert frames[-2]["type"] == "done"
    frames = run_solo(client, {}, user="", sub="sub-sandbox", max_tokens=2)
    assert frames[-1]["code"] == "rate_limited"


def test_allowlisted_cannot_brief_another_users_subscription(make_client):
    frames = run_solo(make_client(), {}, user="mallory")
    assert frames[-1] == {"type": "error", "code": "forbidden", "message": "not your subscription"}


def test_firebase_bad_token_is_unauthenticated(make_client):
    def verify(token):
        raise ValueError("bad")

    client = make_client(auth_mode="firebase", verify=verify)
    with client.websocket_connect("/ws?token=nope") as ws:
        ws.send_json(START)
        assert ws.receive_json()["code"] == "unauthenticated"


def test_firebase_non_allowlisted_user_is_a_visitor(make_client, store):
    store.users["bob"] = {"allowlisted": False}
    client = make_client(auth_mode="firebase", verify=lambda t: "bob", limits=Limits(visitor_per_day=0))
    with client.websocket_connect("/ws?token=t") as ws:
        ws.send_json(START)
        assert ws.receive_json()["code"] == "rate_limited"


def test_visitor_prompt_uses_only_sandbox_deliveries(store):
    assert store.recent_deliveries("sub-alice", None, 8) == []
    assert [d["event"]["title"] for d in store.recent_deliveries("sub-sandbox", None, 8)] == ["Sandbox item"]


def test_invalid_start(make_client):
    with make_client().websocket_connect("/ws") as ws:
        ws.send_json({"type": "weights"})
        assert ws.receive_json()["code"] == "invalid"


def test_stream_steering_scales_and_caps():
    concepts = {
        "a": ConceptDirection("a", torch.tensor([1.0, 0.0]), 10.0, 0.5),
        "b": ConceptDirection("b", torch.tensor([0.0, 1.0]), 10.0, 0.5),
    }
    s = StreamSteering(concepts, norm_cap=12.0)
    s.set_now({"a": 0.25, "unknown": 1.0})
    assert torch.allclose(s.delta, torch.tensor([5.0, 0.0]))  # 0.25 / 0.5 of the max
    s.set_now({"a": 9.0})  # beyond max_weight clamps to the calibrated max
    assert torch.allclose(s.delta, torch.tensor([10.0, 0.0]))
    s.set_now({"a": 0.5, "b": -0.5})  # norm 14.1 capped to 12
    assert abs(float(s.delta.norm()) - 12.0) < 1e-5
    s.request({})
    delta, applied = s.step()
    assert applied and delta is None
    assert s.step() == (None, False)


def test_weights_are_read_not_memory_mapped(tmp_path, monkeypatch):
    """JR-31: on Cloud Run the weights sit on a GCS FUSE mount. Memory-mapped, they were read by
    page faults during .to(cuda) at ~35 MB/s (91 s of the cold start); read whole, gcsfuse streams
    them sequentially. Loading must ask transformers not to mmap."""
    import json

    import transformers

    from briefing.engine import Engine

    seen = {}
    real = transformers.AutoModelForCausalLM.from_pretrained

    def spy(*a, **kw):
        seen.update(kw)
        return real(*a, **kw)

    monkeypatch.setattr(transformers.AutoModelForCausalLM, "from_pretrained", spy)
    cal = tmp_path / "act.json"
    cal.write_text(json.dumps({"model": "sshleifer/tiny-gpt2", "order": [], "concepts": {}, "vector_file": "{id}.f32",
                               "layer": 1, "norm_cap": 60.0}))
    e = Engine.from_files(cal, tmp_path)
    assert seen.get("disable_mmap") is True
    assert next(e.model.parameters()).abs().sum() > 0  # the weights really loaded
    e.hook.remove()
    monkeypatch.setenv("BRIEFING_MMAP", "1")  # local runs with weights on a fast disk may opt back in
    seen.clear()
    Engine.from_files(cal, tmp_path).hook.remove()
    assert seen.get("disable_mmap") is False
