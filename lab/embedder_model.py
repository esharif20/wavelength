"""bge-small-en-v1.5 loader shared by the lab scripts (the embedder service has its own copy)."""
import numpy as np

MODEL_NAME = "BAAI/bge-small-en-v1.5"
MODEL_ID = "bge-small-en-v1.5"
DIM = 384
_model = None


def encode(texts: list[str], batch_size: int = 64) -> np.ndarray:
    """Unit-normalised float32 vectors, one row per text. No query prefix: events and
    subscriptions are embedded the same way so cosine is symmetric."""
    global _model
    if _model is None:
        from sentence_transformers import SentenceTransformer
        _model = SentenceTransformer(MODEL_NAME, device="cpu")
    v = _model.encode(texts, batch_size=batch_size, normalize_embeddings=True, show_progress_bar=False)
    return np.asarray(v, dtype=np.float32)
