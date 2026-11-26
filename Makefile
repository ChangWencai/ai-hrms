SHELL := /bin/sh

.PHONY: init init-s3 up down logs run-api run-api-dev run-worker dev-reset fmt test vet lint security check build clean web-install web-build web-test contracts-check

init:
	./scripts/init-env.sh .env

init-s3: init
	set -a; . ./.env; set +a; sh ./scripts/render-s3-config.sh

up: init-s3
	set -a; . ./.env; set +a; docker compose --profile ai --profile storage up -d --wait

down:
	docker compose down

logs:
	docker compose logs -f --tail=100

run-api: up
	set -a; . ./.env; set +a; go run ./apps/gateway-api

# Embedded local profile: SQLite, in-process cache and broker, no Docker required.
run-api-dev: init
	set -a; . ./.env; set +a; HR_DB_DRIVER=sqlite HR_CACHE_DRIVER=memory HR_BROKER_DRIVER=memory HR_DEV_MAILBOX=1 HR_OTEL_SAMPLE_RATE=0 go run ./apps/gateway-api

run-worker: up
	set -a; . ./.env; set +a; go run ./workers/event-worker

# Remove the embedded SQLite database created by make run-api-dev.
dev-reset:
	rm -f .local/hrms.db .local/hrms.db-shm .local/hrms.db-wal

fmt:
	gofmt -w apps internal workers

test:
	go test ./...

vet:
	go vet ./...

lint:
	go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0 run ./...

security:
	go run golang.org/x/vuln/cmd/govulncheck@v1.10.0 ./...

check: fmt vet test lint

build:
	mkdir -p bin
	go build -trimpath -buildvcs=false -ldflags='-buildid=' -o bin/gateway-api ./apps/gateway-api
	go build -trimpath -buildvcs=false -ldflags='-buildid=' -o bin/event-worker ./workers/event-worker

clean:
	rm -rf bin
# Web application (Vue 3 + TypeScript + Element Plus).
web-install:
	cd apps/web && pnpm install

web-build:
	cd apps/web && pnpm build

web-test:
	cd apps/web && pnpm test

# Validate the OpenAPI, event schema and proto contract sources.
contracts-check:
	node scripts/contracts/check.mjs