#!/bin/bash /ba
set -e

DATABASE_URL="${DATABASE_URL:-postgres://postgres:postgres@localhost:5432/voice_research?sslmode=disable}"

echo "Running migrations..."
goose -dir migrations postgres "$DATABASE_URL" up

echo "Migrations completed successfully!"
