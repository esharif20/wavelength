# Build from the repo root: docker build -f services/tailor/Dockerfile .
# (the truth guard reads the skills taxonomy at /radars/skills/tech.json)
FROM python:3.13-slim
COPY --from=ghcr.io/astral-sh/uv:0.8 /uv /bin/uv
WORKDIR /app
COPY services/tailor/pyproject.toml services/tailor/uv.lock ./
RUN uv sync --frozen --no-dev --no-install-project
COPY services/tailor/ .
COPY radars/skills/tech.json /radars/skills/tech.json
RUN useradd --system --uid 10001 tailor && rm -rf tests tailor/guard/test_guard.py tailor/guard/testdata .venv/lib/*/site-packages/*/tests
USER tailor
ENV PORT=8005 PYTHONUNBUFFERED=1
EXPOSE 8005
CMD ["/app/.venv/bin/python", "app.py"]
