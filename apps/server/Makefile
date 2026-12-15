.PHONY: help build build-collector build-exporter run test migrate-up migrate-down docker-up docker-down clean collect-data export-data

help:
	@echo "Available commands:"
	@echo "  make build           - Build the server binary"
	@echo "  make build-collector - Build the training data collector"
	@echo "  make build-exporter  - Build the training data exporter"
	@echo "  make run             - Run the server locally"
	@echo "  make test            - Run tests"
	@echo "  make migrate-up      - Run database migrations"
	@echo "  make migrate-down    - Rollback database migrations"
	@echo "  make docker-up       - Start services with Docker Compose"
	@echo "  make docker-down     - Stop Docker Compose services"
	@echo "  make clean           - Clean build artifacts"
	@echo ""
	@echo "Training data commands:"
	@echo "  make collect-data QUERIES=queries.txt  - Collect training data from queries file"
	@echo "  make export-data                       - Export training data for fine-tuning"

build:
	go build -o bin/server ./cmd/server

build-collector:
	go build -o bin/collect-training-data ./cmd/collect-training-data

build-exporter:
	go build -o bin/export-training-data ./cmd/export-training-data

run:
	go run ./cmd/server/main.go

test:
	go test -v ./...

migrate-up:
	goose -dir migrations postgres "$(DATABASE_URL)" up

migrate-down:
	goose -dir migrations postgres "$(DATABASE_URL)" down

docker-up:
	docker-compose up -d
	@echo "Waiting for database to be ready..."
	@sleep 5
	docker-compose exec -T postgres psql -U postgres -d voice_research -c "CREATE EXTENSION IF NOT EXISTS \"uuid-ossp\"; CREATE EXTENSION IF NOT EXISTS vector;"
	@echo "Services started successfully!"

docker-down:
	docker-compose down

clean:
	rm -rf bin/
	go clean

# Training data collection (requires server running)
# Usage: make collect-data QUERIES=queries.txt
QUERIES ?= queries.txt
collect-data:
	go run ./cmd/collect-training-data/main.go --queries $(QUERIES)

# Export training data for fine-tuning
export-data:
	go run ./cmd/export-training-data/main.go --format alpaca --output ./training-data

# Local Postgres (docker compose `db` service) — separate from the shared Aiven DB.
local-db-migrate:
	goose -dir migrations postgres "postgres://friday:friday@127.0.0.1:5433/friday?sslmode=disable" up
