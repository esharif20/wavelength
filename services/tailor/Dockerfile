FROM python:3.13-slim
COPY --from=ghcr.io/astral-sh/uv:0.8 /uv /bin/uv
WORKDIR /app
COPY pyproject.toml uv.lock ./
RUN uv sync --frozen --no-dev --no-install-project
COPY . .
RUN useradd --system --uid 10001 tailor && rm -rf tests
USER tailor
ENV PORT=8005 PYTHONUNBUFFERED=1
EXPOSE 8005
CMD ["/app/.venv/bin/python", "app.py"]
