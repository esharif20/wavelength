# Briefing on Cloud Run GPU (L4). Build from the repo root:
#   docker build -f services/briefing/Dockerfile -t briefing .
# The locked torch wheels bundle the CUDA 13.2 runtime. Cloud Run's driver supports CUDA
# up to 13.0, so the base is an NVIDIA CUDA 13.2 image, which ships the forward-compat
# libraries Cloud Run's GPU docs recommend for newer CUDA versions.
FROM ghcr.io/astral-sh/uv:0.13.6 AS uv

FROM nvidia/cuda:13.2.1-base-ubuntu24.04
COPY --from=uv /uv /usr/local/bin/uv
ENV UV_COMPILE_BYTECODE=1 \
    UV_LINK_MODE=copy \
    UV_PYTHON_INSTALL_DIR=/opt/python \
    PYTHONUNBUFFERED=1 \
    PORT=8004 \
    CONCEPTS_DIR=/app/concepts \
    # Weights are not baked into the image (3 GB of Artifact Registry storage). Mount a GCS
    # volume at /models holding a Hugging Face cache, or let the first start download them.
    HF_HOME=/models
WORKDIR /app/services/briefing
COPY services/briefing/pyproject.toml services/briefing/uv.lock ./
RUN uv sync --frozen --no-dev --no-install-project --python 3.12
COPY services/briefing/briefing ./briefing
RUN uv sync --frozen --no-dev --python 3.12
COPY concepts/vectors/*.act.* /app/concepts/vectors/
EXPOSE 8004
CMD ["/app/services/briefing/.venv/bin/python", "-m", "briefing"]
