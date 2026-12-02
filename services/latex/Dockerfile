# Deploy requirements (enforced outside this image, by the Lead):
#  - Cloud Run ingress "internal" so only our own services can call it.
#  - A runtime service account with NO IAM roles.
#  - No network egress: VPC egress "all-traffic" into a network with no route out (or equivalent).
#  - texlive-fonts-extra stays installed: marvosym ships nowhere else in Debian.
# This service compiles untrusted TeX, so nothing reachable from the container may be worth stealing.
FROM python:3.12-slim
COPY --from=ghcr.io/astral-sh/uv:latest /uv /usr/local/bin/uv
RUN apt-get update \
    && apt-get install -y --no-install-recommends \
       texlive-latex-base texlive-latex-recommended texlive-latex-extra \
       texlive-fonts-recommended texlive-fonts-extra \
    && rm -rf /var/lib/apt/lists/*
# Dedicated user: no login shell and no home, so there is no dotfile tree for TeX to read.
RUN useradd --system --no-create-home --home-dir /nonexistent --shell /usr/sbin/nologin texrun
WORKDIR /app
ENV UV_COMPILE_BYTECODE=1 UV_LINK_MODE=copy UV_NO_CACHE=1 PORT=8006
COPY pyproject.toml uv.lock ./
RUN uv sync --frozen --no-dev --no-install-project
# Code and the venv stay root-owned (the default for COPY and RUN above) so a compromised
# process cannot rewrite them; texrun only needs to read and execute.
COPY *.py ./
RUN chmod -R go-w /app
USER texrun
EXPOSE 8006
CMD ["sh", "-c", "exec uv run --no-sync uvicorn app:app --host 0.0.0.0 --port ${PORT}"]
