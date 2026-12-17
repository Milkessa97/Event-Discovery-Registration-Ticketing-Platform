.PHONY: help up down logs reset migrate migrate-down seed gen lint test validate-contracts check-gen check

GO_FILES := $(wildcard *.go libs/*/*.go libs/*/*/*.go services/*/*.go services/*/*/*.go services/*/*/*/*.go services/*/*/*/*/*.go services/*/*/*/*/*/*.go services/*/*/*/*/*/*/*.go tests/*/*.go tools/*/*.go gen/*/*.go gen/*/*/*.go gen/*/*/*/*.go gen/*/*/*/*/*.go)
PROTO_FILES := $(wildcard contracts/proto/*.proto contracts/proto/*/*.proto contracts/proto/*/*/*.proto)
export GOLANGCI_LINT_CACHE ?= $(CURDIR)/tmp/golangci-lint
export BUF_CACHE_DIR ?= $(CURDIR)/tmp/buf

COMPOSE := docker compose $(if $(wildcard .env),--env-file .env) -f deploy/compose/docker-compose.yml

help:
	@echo "Targets: up, down, logs, reset, migrate, migrate-down, seed, gen, lint, test, check"

up:
	$(COMPOSE) up -d --build

down:
	$(COMPOSE) down

logs:
	$(COMPOSE) logs -f

reset:
	$(COMPOSE) down -v

ifeq ($(OS),Windows_NT)
  BASH := "C:/Program Files/Git/bin/bash.exe"
else
  BASH := bash
endif

migrate:
	$(BASH) tools/migrate.sh up

migrate-down:
	$(BASH) tools/migrate.sh down 1

seed:
	go run ./tools/seed

gen:
ifneq ($(strip $(PROTO_FILES)),)
	buf generate
else
	@echo "gen: no .proto files yet; skipping buf generate"
endif
	oapi-codegen --config contracts/openapi/core/oapi-codegen.yaml contracts/openapi/core/v1.yaml
	oapi-codegen --config contracts/openapi/ticketing/oapi-codegen.yaml contracts/openapi/ticketing/v1.yaml
	sqlc generate -f services/core/sqlc.yaml
	sqlc generate -f services/ticketing/sqlc.yaml

lint:
ifeq ($(strip $(GO_FILES)),)
	@echo "lint: no Go packages yet; skipping golangci-lint and go vet"
else
	golangci-lint run ./...
	go vet ./...
endif

test:
ifeq ($(strip $(GO_FILES)),)
	@echo "test: no Go packages yet; skipping go test"
else
	go test ./...
endif

validate-contracts:
ifneq ($(strip $(PROTO_FILES)),)
	buf lint
else
	@echo "validate-contracts: no .proto files yet; skipping buf lint"
endif
	sqlc compile -f services/core/sqlc.yaml
	sqlc compile -f services/ticketing/sqlc.yaml

check-gen: gen
	git diff --exit-code gen/ services/core/internal/adapters/postgres/sqlcdb/ services/ticketing/internal/adapters/postgres/sqlcdb/

check: lint test validate-contracts check-gen
	@echo "make check passed"
