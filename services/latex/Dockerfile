# Deployed by the Lead on Cloud Run with internal-only ingress and a service account that has
# no permissions: this service compiles untrusted TeX and must not be able to reach anything.
FROM python:3.12-slim
COPY --from=ghcr.io/astral-sh/uv:latest /uv /usr/local/bin/uv
# Jake's template needs enumitem/titlesec/fullpage (latex-extra) and marvosym (fonts-extra).
# fonts-extra is the big one, but marvosym ships nowhere else in Debian.
RUN apt-get update \
    && apt-get install -y --no-install-recommends \
       texlive-latex-base texlive-latex-recommended texlive-latex-extra \
       texlive-fonts-recommended texlive-fonts-extra \
    && rm -rf /var/lib/apt/lists/*
WORKDIR /app
ENV UV_COMPILE_BYTECODE=1 UV_LINK_MODE=copy UV_NO_CACHE=1 PORT=8006
COPY pyproject.toml uv.lock ./
RUN uv sync --frozen --no-dev --no-install-project
COPY *.py ./
RUN useradd --system --no-create-home app
USER app
EXPOSE 8006
CMD ["sh", "-c", "exec uv run --no-sync uvicorn app:app --host 0.0.0.0 --port ${PORT}"]
