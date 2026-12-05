FROM python:3.12-slim
COPY --from=ghcr.io/astral-sh/uv:latest /uv /usr/local/bin/uv
WORKDIR /app
ENV UV_COMPILE_BYTECODE=1 UV_LINK_MODE=copy UV_NO_CACHE=1 HF_HOME=/models PORT=8001
COPY pyproject.toml uv.lock ./
RUN uv sync --frozen --no-dev --no-install-project
COPY model.py ./
# Bake the ONNX model and tokenizer into the image so a cold start does not download them.
RUN uv run --no-sync python -c "from model import model_files; print(model_files())"
COPY *.py ./
ENV HF_HUB_OFFLINE=1
CMD ["uv", "run", "--no-sync", "python", "app.py"]
