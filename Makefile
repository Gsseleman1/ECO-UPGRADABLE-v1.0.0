.PHONY: build-cli up down infra-up infra-down migrate seed dev dev-api dev-console test test-integration build check tarball

up: infra-up

down: infra-down

infra-up:
	docker compose up -d

infra-down:
	docker compose down

migrate:
	@for f in migrations/*.sql; do \
		echo "Applying $$f..."; \
		psql "$$DATABASE_URL" -f "$$f"; \
	done

seed:
	psql "$$DATABASE_URL" -f seeds/demo_seed.sql

dev: infra-up
	@echo "Starting control plane on :8080 and console on :3000 (Ctrl-C stops both)"
	@trap 'kill 0' INT TERM; \
	( cd services/control-plane && DATABASE_URL="$${DATABASE_URL:-postgres://eco:eco_dev_password@localhost:5432/eco_upgradable?sslmode=disable}" NATS_URL="$${NATS_URL:-nats://localhost:4222}" go run ./cmd/server ) & \
	( pnpm --filter @eco/console dev ) & \
	wait

dev-api:
	cd services/control-plane && go run ./cmd/server

dev-console:
	pnpm --filter @eco/console dev

test:
	cd services/control-plane && go test ./...

test-integration:
	./scripts/test-integration.sh

build-cli:
	cd services/control-plane && mkdir -p bin && go build -o bin/popdeploy ./cmd/eco-cli && cp bin/popdeploy bin/eco-cli

build:
	cd services/control-plane && go build ./... && go test -c -o /dev/null ./internal/integration/... && mkdir -p bin && go build -o bin/popdeploy ./cmd/eco-cli && cp bin/popdeploy bin/eco-cli
	pnpm --filter @eco/shared-types typecheck
	pnpm --filter @eco/console build

check: test build
