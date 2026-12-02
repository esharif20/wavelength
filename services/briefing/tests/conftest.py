import os

os.environ.setdefault("HF_HUB_OFFLINE", "1")

import pytest
import torch
from fastapi.testclient import TestClient
from transformers import AutoModelForCausalLM, AutoTokenizer

from briefing.app import create_app
from briefing.engine import Engine
from briefing.guard import Limits
from briefing.steering import ConceptDirection, SamplingConfig
from briefing.store import MemoryStore

TINY = "sshleifer/tiny-gpt2"


@pytest.fixture(scope="session")
def tiny():
    tok = AutoTokenizer.from_pretrained(TINY)
    model = AutoModelForCausalLM.from_pretrained(TINY, dtype=torch.float32).eval()
    return model, tok


@pytest.fixture
def engine(tiny):
    model, tok = tiny
    # hidden size is 2; two orthogonal unit directions with a strength large enough to move greedy argmax
    concepts = {
        "a": ConceptDirection("a", torch.tensor([1.0, 0.0]), 50.0, 0.6),
        "b": ConceptDirection("b", torch.tensor([0.0, 1.0]), 50.0, 0.6),
    }
    e = Engine(model, tok, layer=1, concepts=concepts, norm_cap=60.0, sampling=SamplingConfig(temperature=0.0))
    yield e
    e.hook.remove()


@pytest.fixture
def store():
    return MemoryStore(
        users={"alice": {"allowlisted": True}},
        subscriptions={"sub-alice": {"owner_uid": "alice", "text": "small model inference"}},
        deliveries=[
            {"sub_id": "sub-alice", "owner_uid": "alice", "event": {"title": "A paper on batching", "source": "arxiv", "published_at": "2026-11-30"}},
            {"sub_id": "sub-sandbox", "owner_uid": "visitor", "sandbox": True, "event": {"title": "Sandbox item", "source": "hn", "published_at": "2026-11-29"}},
        ],
    )


@pytest.fixture
def make_client(engine, store):
    def make(limits=None, auth_mode="dev", verify=None):
        kw = {"verify": verify} if verify else {}
        app = create_app(engine=engine, store=store, limits=limits or Limits(), auth_mode=auth_mode, **kw)
        return TestClient(app)

    return make


def collect(ws, on_token=None):
    """Read frames until done or error; returns the list of frames."""
    frames = []
    while True:
        f = ws.receive_json()
        frames.append(f)
        if on_token and f["type"] == "token":
            on_token(f)
        if f["type"] in ("done", "error"):
            if f["type"] == "done":
                frames.append(ws.receive_json())  # trailing budget frame
            return frames


def tokens(frames):
    return {f["i"]: f["text"] for f in frames if f["type"] == "token"}
