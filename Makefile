.PHONY: up down logs build test smoke

up: ## Start the gateway and wait until it is healthy
	docker compose up -d --wait

down: ## Stop the gateway; data is kept
	docker compose down

logs:
	docker compose logs -f litellm

build: ## Build bin/agentctl
	go build -o bin/agentctl ./cmd/agentctl

test:
	go vet ./...
	go test -race ./...

smoke: build ## Check the running gateway with real, very cheap requests
	./scripts/smoke.sh
