# Build context for this Dockerfile is voice-research-assistant/ itself (the
# normal single-service setup — this is also what Railway uses when the
# service's root directory is set to this folder). The BRD-generation subset
# of friday-planner is vendored into ./friday-planner-brd/ specifically so
# this stays self-contained — see that folder's note below.

FROM golang:1.25-alpine AS builder

RUN apk add --no-cache git gcc musl-dev

WORKDIR /app

COPY go.mod go.sum ./
RUN go mod download

COPY . .

RUN CGO_ENABLED=1 GOOS=linux go build -a -installsuffix cgo -o server ./cmd/server

FROM alpine:latest

RUN apk --no-cache add ca-certificates python3 py3-pip

WORKDIR /root/

COPY --from=builder /app/server .
COPY --from=builder /app/migrations ./migrations
COPY --from=builder /app/persona.json ./persona.json

# Bundle the BRD-generation subset of friday-planner (internal/planning shells
# out to generate_brd.py). This is a vendored copy under ./friday-planner-brd/
# — NOT the sibling ../friday-planner/ project — kept minimal and deliberately
# skipping the standalone voice-loop deps (groq/sounddevice/scipy/numpy); see
# friday-planner-brd/requirements-brd.txt. If you change
# friday-planner/modules/{config,transcript,brd_generator,gemma_client}.py or
# generate_brd.py, re-sync the copy into friday-planner-brd/.
RUN python3 -m venv /opt/venv
ENV PATH="/opt/venv/bin:$PATH"
COPY friday-planner-brd/requirements-brd.txt ./friday-planner-brd/requirements-brd.txt
RUN pip install --no-cache-dir -r ./friday-planner-brd/requirements-brd.txt
COPY friday-planner-brd/modules ./friday-planner-brd/modules
COPY friday-planner-brd/generate_brd.py ./friday-planner-brd/generate_brd.py

ENV FRIDAY_PLANNER_PATH=/root/friday-planner-brd

EXPOSE 8080

CMD ["./server"]
