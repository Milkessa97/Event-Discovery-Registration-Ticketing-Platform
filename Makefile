.PHONY: help up down gen test migrate seed lint check

help:
	@echo "Targets: up, down, gen, test, migrate, seed, lint, check"

up:
	@echo "TODO(P0): wire docker compose up once deploy/compose/docker-compose.yml is added"

down:
	@echo "TODO(P0): wire docker compose down once deploy/compose/docker-compose.yml is added"

gen:
	@echo "TODO(P0): wire contract codegen once contracts/ generators are chosen"

migrate:
	@echo "TODO(P0): wire golang-migrate once service migrations are added"

seed:
	@echo "TODO(P0): wire seed script once tools/seed is added"

lint:
	go vet ./...

test:
	go test ./...

check: lint test
	@echo "TODO(P0): add golangci-lint, import-boundary lint, contract validation, and make gen diff check"
