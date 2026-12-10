FROM ghcr.io/astral-sh/uv:0.13.0 AS uv

FROM python:3.13-slim
COPY --from=uv /uv /usr/local/bin/uv
WORKDIR /app
COPY pyproject.toml uv.lock ./
RUN uv sync --locked --no-dev --no-install-project
COPY chainlens_ai ./chainlens_ai
USER 65532:65532
ENTRYPOINT ["/app/.venv/bin/uvicorn", "chainlens_ai.main:app", "--host", "0.0.0.0", "--port", "8000"]
