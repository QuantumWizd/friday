# Friday — one image: the Svelte UI (apps/web) is built first, then embedded
# into the Go server (apps/server), which serves both the API and the UI.
#
# Build context is the REPO ROOT:
#   docker build -t friday .
# (On Railway, leave the service's root directory as the repo root.)

# ---- 1. Web UI ---------------------------------------------------------------
FROM node:22-alpine AS web
WORKDIR /repo
COPY package.json package-lock.json* ./
COPY apps/web/package.json apps/web/
RUN npm ci || npm install
COPY apps/web apps/web
# Vite writes straight into the Go package that embeds it.
RUN mkdir -p apps/server/internal/webui && npm run build

# ---- 2. Go server ------------------------------------------------------------
FROM golang:1.25-bookworm AS builder
WORKDIR /app
COPY apps/server/go.mod apps/server/go.sum ./
RUN go mod download
COPY apps/server/ .
COPY --from=web /repo/apps/server/internal/webui/dist ./internal/webui/dist
RUN CGO_ENABLED=1 GOOS=linux go build -a -installsuffix cgo -o server ./cmd/server

# ---- 3. Runtime --------------------------------------------------------------
FROM python:3.12-slim-bookworm
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates && rm -rf /var/lib/apt/lists/*
WORKDIR /root/

COPY --from=builder /app/server .
COPY --from=builder /app/migrations ./migrations
COPY --from=builder /app/persona.json ./persona.json

# One venv for the Python helpers the server shells out to.
RUN python3 -m venv /opt/venv
ENV PATH="/opt/venv/bin:$PATH"

# BRD generation (internal/planning shells out to generate_brd.py). This is
# the vendored subset in apps/server/friday-planner-brd/ — see its README.
COPY apps/server/friday-planner-brd/requirements-brd.txt ./friday-planner-brd/requirements-brd.txt
RUN pip install --no-cache-dir -r ./friday-planner-brd/requirements-brd.txt
COPY apps/server/friday-planner-brd/modules ./friday-planner-brd/modules
COPY apps/server/friday-planner-brd/generate_brd.py ./friday-planner-brd/generate_brd.py
ENV FRIDAY_PLANNER_PATH=/root/friday-planner-brd

# Stock forecasts run in a separate service (apps/server/forecaster, its own
# Dockerfile) — point FRIDAY_FORECASTER_URL at it.

EXPOSE 7080
CMD ["./server"]
