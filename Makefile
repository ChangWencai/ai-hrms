SHELL := /bin/sh

.PHONY: seed-demo migrate image-build image-build-worker init init-s3 up down logs run-api run-api-dev run-worker dev-reset smoke smoke-business smoke-approval smoke-security smoke-concurrency smoke-idempotency smoke-ess fmt test vet lint security check build clean web-install web-build web-test contracts-check
.PHONY: image-build-parser-test image-test-parser

# 构建生产镜像(需要 Docker 至少有 4 GB 可用内存)。
image-build:
	docker build --build-arg BUILD_TARGET=gateway-api -t aihr/hrms-gateway-api .

image-build-worker:
	docker build --build-arg BUILD_TARGET=event-worker -t aihr/hrms-event-worker .

# Test image inherits the gateway runtime; the production image has no test binary.
image-build-parser-test:
	docker build --build-arg BUILD_TARGET=gateway-api --target parser-test -t aihr/hrms-parser-test .

# This is a positive compatibility check, not expected to pass under a policy
# that denies the parser namespaces. Optionally supply an approved seccomp JSON.
image-test-parser: image-build-parser-test
	docker run --rm --network none --read-only --cap-drop ALL --security-opt no-new-privileges \
		$(if $(PARSER_SECCOMP_PROFILE),--security-opt "seccomp=$(PARSER_SECCOMP_PROFILE)") \
		-e HR_TEST_PARSER_SANDBOX=1 aihr/hrms-parser-test -test.v -test.run '^(TestPDFWorkerRealDocument|TestPackagedSandbox)$$'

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
	set -a; . ./.env; set +a; HR_DB_DRIVER=sqlite HR_CACHE_DRIVER=memory HR_BROKER_DRIVER=memory HR_STORAGE_DRIVER=fs HR_DEV_MAILBOX=1 HR_OTEL_SAMPLE_RATE=0 go run ./apps/gateway-api

# The worker takes HR_WORKER_NODE_ID (default 2) so it never shares the API's
# Snowflake node id; identical ids would mint colliding primary keys.
run-worker: up
	set -a; . ./.env; set +a; HR_CONSUMER_ROLE=worker go run ./workers/event-worker

# End-to-end checks against a running gateway (source .env first).
smoke:
	set -a; . ./.env; set +a; python3 scripts/smoke/smoke.py

# Deep business chains: recruitment→onboarding, payroll run/approve, performance review.
smoke-business:
	set -a; . ./.env; set +a; python3 scripts/smoke/business.py

# Approval reachability: attendance request endpoints and their permission wiring.
smoke-approval:
	set -a; . ./.env; set +a; python3 scripts/smoke/approval.py

# Security checks: knowledge ACL replacement, citation lookup, AI confirmation flow.
smoke-security:
	set -a; . ./.env; set +a; python3 scripts/smoke/security.py

# Concurrency checks: optimistic locking and idempotent writes.
smoke-concurrency:
	set -a; . ./.env; set +a; python3 scripts/smoke/concurrency.py

# Idempotency checks: replay, key reuse and concurrent duplicates.
smoke-idempotency:
	set -a; . ./.env; set +a; python3 scripts/smoke/idempotency.py
smoke-ess:
	set -a; . ./.env; set +a; HR_SMOKE_LOG=$${HR_SMOKE_LOG:-/tmp/api.log} python3 scripts/smoke/ess_flow.py


# Create the fixed demo account (13800000000 / aihr-demo-2026) on the real backend.
# Uses the dev verification code from .env; nothing secret is printed.
seed-demo:
	set -a; . ./.env; set +a; python3 scripts/dev/seed_demo_account.py

# Apply pending SQL migrations to the configured database.
# A database initialised by docker-entrypoint-initdb.d has no schema_migrations
# ledger; adopt it once with: make migrate ADOPT=0016
migrate:
	set -a; . ./.env; set +a; \
	HR_MYSQL_ADDR=$${HR_MYSQL_ADDR:-127.0.0.1:$${HR_MYSQL_PORT:-13306}} \
	HR_MYSQL_DATABASE=$${HR_MYSQL_DATABASE:-hrms} \
	HR_MIGRATE_MYSQL_USER=$${HR_MIGRATE_MYSQL_USER:-root} \
	HR_MIGRATE_MYSQL_PASSWORD=$${HR_MIGRATE_MYSQL_PASSWORD:-$${MYSQL_ROOT_PASSWORD}} \
	go run ./apps/migrate -dir migrations $(if $(ADOPT),-baseline-through $(ADOPT),)

# Remove the embedded SQLite database created by make run-api-dev.
# Backups: MySQL consistent snapshot plus the object-store volume.
backup:
	scripts/ops/backup.sh

# Restore: pass a backup directory, optionally a target database for rehearsals.
# make restore BACKUP=.local/backups/<stamp> [DATABASE=hrms_restore_check]
restore:
	@test -n "$(BACKUP)" || (echo "用法: make restore BACKUP=<备份目录> [DATABASE=<库名>]" && exit 1)
	scripts/ops/restore.sh "$(BACKUP)" $(if $(DATABASE),--database $(DATABASE),) --yes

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
	go build -trimpath -buildvcs=false -ldflags='-buildid=' -o bin/migrate ./apps/migrate

clean:
	rm -rf bin
# Web application (Vue 3 + TypeScript + Element Plus).
web-install:
	cd apps/web && pnpm install

web-build:
	cd apps/web && pnpm build

web-test:
	cd apps/web && pnpm test

# Generate Go gRPC stubs from contracts/proto. Requires protoc plus the Go
# plugins; generated code lands in api/gen/go and is compiled with the module.
proto-gen:
	go install google.golang.org/protobuf/cmd/protoc-gen-go@v1.36.12
	go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@v1.5.1
	protoc -I contracts/proto \
		--go_out=api/gen/go --go_opt=module=example.com/aihr/hrms/api/gen/go \
		--go_opt=Mhr/v1/employee.proto=example.com/aihr/hrms/api/gen/go/aihr/v1 \
		--go-grpc_out=api/gen/go --go-grpc_opt=module=example.com/aihr/hrms/api/gen/go \
		--go-grpc_opt=Mhr/v1/employee.proto=example.com/aihr/hrms/api/gen/go/aihr/v1 \
		contracts/proto/hr/v1/employee.proto contracts/proto/hr/v1/attendance.proto \
		contracts/proto/hr/v1/workflow.proto contracts/proto/hr/v1/knowledge.proto

# Validate the SQL baseline and ordered migrations without a MySQL server.
db-check:
	node scripts/db/check-migrations.mjs
	node scripts/contracts/check-routes.mjs --strict
	node scripts/contracts/check-handler-guards.mjs
	node scripts/contracts/check-web-api.mjs

# Validate the OpenAPI, event schema and proto contract sources.
contracts-check:
	node scripts/contracts/check.mjs
	node scripts/contracts/check-web-api.mjs
	node scripts/contracts/check-permissions.mjs
	node scripts/contracts/check-api-doc.mjs
	node scripts/contracts/check-web-capabilities.mjs
	node scripts/contracts/check-web-routes.mjs
