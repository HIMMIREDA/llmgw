# Run `make help` to list commands.
BINARY  := bin/llmgw
PKG     := ./...
IMAGE   := llmgw:dev

.DEFAULT_GOAL := help
.PHONY: help build run test cover lint fmt tidy docker clean

help: ## Show this help
	@grep -E '^[a-zA-Z_-]+:.*?## ' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*?## "}; {printf "  %-8s %s\n", $$1, $$2}'

build: ## Compile the gateway into bin/llmgw
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o $(BINARY) ./cmd/llmgw

run: ## Run locally (uses ./config.yaml or the CONFIG_PATH env var)
	go run ./cmd/llmgw

test: ## Run all tests with the race detector
	go test -race -count=1 $(PKG)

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

clean: ## Remove build output
	rm -rf bin coverage.out
