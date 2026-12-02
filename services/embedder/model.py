"""bge-small-en-v1.5 wrapper. Vectors are unit-normalised float32, no query prefix."""
import numpy as np

MODEL_NAME = "BAAI/bge-small-en-v1.5"
MODEL_ID = "bge-small-en-v1.5"
DIM = 384


class Model:
    def __init__(self) -> None:
        from sentence_transformers import SentenceTransformer
        self._m = SentenceTransformer(MODEL_NAME, device="cpu")

    def encode(self, texts: list[str]) -> np.ndarray:
        v = self._m.encode(texts, batch_size=32, normalize_embeddings=True, show_progress_bar=False)
        return np.asarray(v, dtype=np.float32)
