# Friday stock forecaster — ARIMAX, SARIMAX, exponential smoothing, LSTM.
# A separate service so the main Friday image stays small.
#   Local:   make forecaster        (docker compose, http://localhost:7090)
#   Railway: new service, root directory = apps/server/forecaster
FROM python:3.12-slim-bookworm

ENV PYTHONDONTWRITEBYTECODE=1 PYTHONUNBUFFERED=1 PORT=7090
WORKDIR /app

# CPU-only PyTorch: ~1 GB smaller than the default CUDA build.
COPY requirements.txt .
RUN pip install --no-cache-dir torch --index-url https://download.pytorch.org/whl/cpu \
 && pip install --no-cache-dir -r requirements.txt

COPY forecast.py server.py ./
RUN useradd -m app && chown -R app /app
USER app

EXPOSE 7090
HEALTHCHECK --interval=30s --timeout=5s CMD python -c "import urllib.request,os; urllib.request.urlopen(f'http://127.0.0.1:{os.environ.get(\"PORT\",\"7090\")}/health')"
CMD ["python", "server.py"]
