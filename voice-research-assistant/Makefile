.PHONY: help build run test migrate-up migrate-down docker-up docker-down clean

help:
	@echo "Available commands:"
	@echo "  make build        - Build the server binary"
	@echo "  make run          - Run the server locally"
	@echo "  make test         - Run tests"
	@echo "  make migrate-up   - Run database migrations"
	@echo "  make migrate-down - Rollback database migrations"
	@echo "  make docker-up    - Start services with Docker Compose"
	@echo "  make docker-down  - Stop Docker Compose services"
	@echo "  make clean        - Clean build artifacts"

build:
	go build -o bin/server ./cmd/server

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
