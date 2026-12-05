import pytest

import llm


@pytest.fixture(autouse=True)
def fake_model_price(monkeypatch):
    """The fakes call themselves "fake-flash"; give it gemini-3.1-flash-lite's rates so the
    monthly ceiling admits them. Unknown models are refused in production."""
    monkeypatch.setitem(llm.PRICES, "fake-flash", llm.PRICES["gemini-3.1-flash-lite"])

import pytest as _pytest


@_pytest.fixture(autouse=True)
def _fresh_process_caches():
    """The per-process vector caches (cover bullet vectors, select vectors) start empty in each test."""
    import cover
    import selectsteer
    cover._BULLET_VECS.clear()
    selectsteer._VECS.clear()
    yield
