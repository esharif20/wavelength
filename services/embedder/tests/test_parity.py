"""The ONNX runtime must keep the vector space of the torch / sentence-transformers model it replaced.

fixtures/parity_vectors.npy holds the old model's vectors for fixtures/parity_texts.json (fictional job titles,
requirements, cover-letter sentences, edge cases and texts past the 512-token limit), made with torch 2.15.0,
sentence-transformers 6.3.0, transformers 5.25.1, tokenizers 0.23.3.
"""
import json
from pathlib import Path

import numpy as np
import pytest

FIXTURES = Path(__file__).parent / "fixtures"


@pytest.fixture(scope="module")
def vectors():
    from model import DIM, Model
    texts = json.loads((FIXTURES / "parity_texts.json").read_text())
    old = np.load(FIXTURES / "parity_vectors.npy")
    new = Model().encode(texts)
    assert new.shape == old.shape == (len(texts), DIM) and new.dtype == np.float32
    return old, new


@pytest.mark.slow
def test_same_vectors_as_sentence_transformers(vectors):
    old, new = vectors
    assert np.allclose(np.linalg.norm(new, axis=1), 1, atol=1e-5)
    cos = (old * new).sum(1)
    assert cos.min() >= 0.999, f"min cosine {cos.min():.6f}"


@pytest.mark.slow
def test_same_nearest_neighbour(vectors):
    """Each text as a query against all the others: the top hit must not change."""
    old, new = vectors

    def top1(v):
        sims = v @ v.T
        np.fill_diagonal(sims, -np.inf)
        return sims.argmax(1)

    assert (top1(old) == top1(new)).all()
