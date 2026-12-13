# Friday monorepo — apps/web (Svelte UI) + apps/server (Go API, serves the UI)
.PHONY: help install forecaster forecaster-logs forecaster-stop web check server build run dev dev-web dev-server docker

help:
	@echo "make install     - install web dependencies (npm)"
	@echo "make forecaster  - build + start the stock forecaster in Docker on :7090 (PyTorch inside)"
	@echo "make build       - build the UI, then the server binary (apps/server/bin/server)"
	@echo "make run         - build everything and run the server on :7080"
	@echo "make dev         - Go server on :7080 + Vite with live reload on :7173"
	@echo "make check       - type-check the Svelte app"
	@echo "make docker      - build the single Docker image"

install:
	npm install

# Hourly stock forecaster (ARIMAX, SARIMAX, ETS, LSTM) in Docker on :7090.
# First build downloads PyTorch (a few minutes); after that it starts instantly.
COMPOSE = docker compose -f apps/server/docker-compose.yml
forecaster:
	$(COMPOSE) up -d --build forecaster
	@printf 'Waiting for the forecaster '; for i in $$(seq 1 60); do curl -fsS http://localhost:7090/health >/dev/null 2>&1 && break; printf '.'; sleep 1; done; echo
	@curl -fsS http://localhost:7090/health && echo
	@grep -q '^FRIDAY_FORECASTER_URL=' apps/server/.env 2>/dev/null || echo 'FRIDAY_FORECASTER_URL=http://localhost:7090' >> apps/server/.env

forecaster-logs:
	$(COMPOSE) logs -f forecaster

forecaster-stop:
	$(COMPOSE) stop forecaster

web: install
	npm run build

check:
	npm run check

server:
	cd apps/server && go build -o bin/server ./cmd/server

build: web server

run: build
	cd apps/server && ./bin/server

dev-server:
	cd apps/server && go run ./cmd/server

dev-web:
	npm run dev

# Runs both; Ctrl-C stops both. Vite starts once the Go server answers
# /health, so the UI's first requests don't hit a server that is still booting.
PORT ?= $(shell grep -E '^SERVER_PORT=' apps/server/.env 2>/dev/null | cut -d= -f2 | tr -d '"' || echo 7080)
dev:
	@$(COMPOSE) up -d --no-build forecaster >/dev/null 2>&1 && echo "Forecaster running on :7090" || echo "Forecaster not running (optional) — 'make forecaster' to build it"
	@trap 'kill 0' INT TERM EXIT; \
	$(MAKE) --no-print-directory dev-server & \
	printf 'Waiting for Friday on :%s ' "$(PORT)"; \
	for i in $$(seq 1 120); do \
	  curl -fsS "http://localhost:$(PORT)/health" >/dev/null 2>&1 && break; \
	  printf '.'; sleep 1; \
	done; echo; \
	$(MAKE) --no-print-directory dev-web & wait

docker:
	docker build -t friday .
