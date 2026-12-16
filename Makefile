-include .env
export

PHONY: build-web build server-run infra-up infra-reset, migrate-up, migrate-down

web-build:
	@cd web && npm ci && npm run build

build:
	@go build -o bin/hux-server ./cmd/server

build-cli:
	@go build -o bin/hux ./cmd/cli

server-run:
	@go run cmd/server/main.go

infra-up:
	@docker compose -f docker-compose.local.yml up -d

infra-reset:
	@docker compose -f docker-compose.local.yml down -v && docker compose -f docker-compose.local.yml up -d

migrate-up:
	goose postgres "$(DATABASE_URL)" up

migrate-down:
	goose postgres "$(DATABASE_URL)" down