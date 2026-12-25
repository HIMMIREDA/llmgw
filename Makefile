# Run `make help` to list commands.
BINARY  := bin/llmgw
PKG     := ./...
IMAGE   := llmgw:dev

# Load test settings, e.g. make load_test RATE=2000 STREAM=1
RATE     ?= 1000
DURATION ?= 30s
STREAM   ?= 0

.DEFAULT_GOAL := help
.PHONY: help build run test cover lint fmt tidy docker up down logs clean bench load_test

help: ## Show this help
	@grep -E '^[a-zA-Z_-]+:.*?## ' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*?## "}; {printf "  %-10s %s\n", $$1, $$2}'

build: ## Compile the gateway into bin/llmgw
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o $(BINARY) ./cmd/llmgw

run: ## Run locally (uses ./config.yaml or the CONFIG_PATH env var)
	go run ./cmd/llmgw

test: ## Run all tests with the race detector
	go test -race -count=1 $(PKG)

bench: ## Run bench tests
	go test -run='^$$' -bench='.' -benchmem $(PKG)

load_test: ## Run the k6 load test (RATE=1000 DURATION=30s STREAM=0)
	docker run --rm -i --network host -e K6_WEB_DASHBOARD=true -e RATE=$(RATE) -e DURATION=$(DURATION) -e STREAM=$(STREAM) grafana/k6 run - < bench/chat.js

cover: ## Run tests and open an HTML coverage report
	go test -race -coverprofile=coverage.out $(PKG)
	go tool cover -html=coverage.out

lint: ## Run golangci-lint (config in .golangci.yml)
	golangci-lint run

fmt: ## Format code (gofmt + goimports via golangci-lint)
	golangci-lint fmt

tidy: ## Sync go.mod / go.sum with the imports
	go mod tidy

docker: ## Build the container image
	docker build -t $(IMAGE) .

up: ## Start the full stack (gateway, Redis, Postgres, Prometheus, Grafana)
	docker compose -f deploy/docker-compose.yml up -d --build

down: ## Stop the stack (add -v to the command to also delete its data)
	docker compose -f deploy/docker-compose.yml down

logs: ## Follow the gateway logs
	docker compose -f deploy/docker-compose.yml logs -f llmgw

clean: ## Remove build output
	rm -rf bin coverage.out
