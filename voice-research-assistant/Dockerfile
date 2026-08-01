# Build context for this Dockerfile is the REPO ROOT (the "friday" folder that
# contains both voice-research-assistant/ and friday-planner/ as siblings) —
# not voice-research-assistant/ itself — so it can also bundle friday-planner
# for BRD generation. See docker-compose.yml's build.context, and if deploying
# on Railway, set the service's root directory / build context accordingly.

FROM golang:1.25-alpine AS builder

RUN apk add --no-cache git gcc musl-dev

WORKDIR /app

COPY voice-research-assistant/go.mod voice-research-assistant/go.sum ./
RUN go mod download

COPY voice-research-assistant/. .

RUN CGO_ENABLED=1 GOOS=linux go build -a -installsuffix cgo -o server ./cmd/server

FROM alpine:latest

RUN apk --no-cache add ca-certificates python3 py3-pip

WORKDIR /root/

COPY --from=builder /app/server .
COPY --from=builder /app/migrations ./migrations
COPY --from=builder /app/persona.json ./persona.json

# Bundle friday-planner for BRD generation only (internal/planning shells out
# to generate_brd.py). This deliberately skips the standalone voice-loop deps
# (groq/sounddevice/scipy/numpy) — see requirements-brd.txt.
RUN python3 -m venv /opt/venv
ENV PATH="/opt/venv/bin:$PATH"
COPY friday-planner/requirements-brd.txt ./friday-planner/requirements-brd.txt
RUN pip install --no-cache-dir -r ./friday-planner/requirements-brd.txt
COPY friday-planner/modules ./friday-planner/modules
COPY friday-planner/generate_brd.py ./friday-planner/generate_brd.py

ENV FRIDAY_PLANNER_PATH=/root/friday-planner

EXPOSE 8080

CMD ["./server"]
