import pytest

import llm


@pytest.fixture(autouse=True)
def fake_model_price(monkeypatch):
    """The fakes call themselves "fake-flash"; give it gemini-3.1-flash-lite's rates so the
    monthly ceiling admits them. Unknown models are refused in production."""
    monkeypatch.setitem(llm.PRICES, "fake-flash", llm.PRICES["gemini-3.1-flash-lite"])
