.PHONY: up down logs

up: ## Start the gateway and wait until it is healthy
	docker compose up -d --wait

down: ## Stop the gateway; data is kept
	docker compose down

logs:
	docker compose logs -f litellm
