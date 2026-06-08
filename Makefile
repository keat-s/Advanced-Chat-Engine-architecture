.PHONY: up down build test test-integration vet run-api run-archiver fmt

# Start Postgres + Redis for local development / integration tests.
up:
	docker compose up -d --wait

down:
	docker compose down -v

build:
	go build ./...

fmt:
	gofmt -w internal cmd

vet:
	go vet ./...

# Unit tests (no external dependencies required).
test:
	go test ./...

# Integration tests: requires `make up` first. Exercises the full stack against
# live Postgres + Redis.
test-integration:
	INTEGRATION=1 \
	DATABASE_URL=postgres://chat:chat@localhost:5432/chat?sslmode=disable \
	REDIS_ADDR=localhost:6379 \
	go test -tags=integration -count=1 ./internal/server/... ./internal/archive/...

run-api:
	go run ./cmd/api

run-archiver:
	go run ./cmd/archiver
