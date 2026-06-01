.PHONY: up down build run-api run-worker refresh test lint tidy seed help

# ─── Docker ──────────────────────────────────────────────────────────────────
up:          ## Start all services (postgres + api + worker)
	docker compose up --build -d

down:        ## Stop and remove containers
	docker compose down

logs:        ## Tail all container logs
	docker compose logs -f

db-shell:    ## Open a psql shell inside the database container
	docker compose exec postgres psql -U prisma -d prismadb

# ─── Local Dev (no Docker) ───────────────────────────────────────────────────
run-api:     ## Run the API server locally (requires DB running)
	go run ./cmd/server

run-worker:  ## Run the ETL worker in scheduler mode locally
	go run ./cmd/worker

refresh:     ## Run a one-shot ETL refresh immediately (dev convenience)
	RUN_NOW=true go run ./cmd/worker

# ─── Build ───────────────────────────────────────────────────────────────────
build:       ## Build both binaries
	go build -o bin/api ./cmd/server
	go build -o bin/worker ./cmd/worker

# ─── Testing & Quality ───────────────────────────────────────────────────────
test:        ## Run all tests
	go test ./... -v -timeout 60s

lint:        ## Run golangci-lint (install: https://golangci-lint.run/usage/install/)
	golangci-lint run ./...

tidy:        ## Tidy go.mod
	go mod tidy

# ─── Database ────────────────────────────────────────────────────────────────
migrate:     ## Apply migrations manually (Docker must be running)
	cat migrations/001_schema.sql | docker compose exec -T postgres psql -U prisma -d prismadb

# ─── Help ────────────────────────────────────────────────────────────────────
help:        ## Show this help
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*?## "}; {printf "\033[36m%-16s\033[0m %s\n", $$1, $$2}'
