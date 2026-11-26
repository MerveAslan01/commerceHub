.PHONY: init up seed down test e2e
init:
	@test -f .env || (umask 077; set -e; { for name in POSTGRES_PASSWORD RABBITMQ_PASSWORD JWT_SECRET IDENTITY_DB_PASSWORD CATALOG_DB_PASSWORD INVENTORY_DB_PASSWORD ORDERS_DB_PASSWORD PAYMENTS_DB_PASSWORD NOTIFICATIONS_DB_PASSWORD DEMO_PASSWORD; do printf '%s=%s\n' "$$name" "$$(openssl rand -hex 24)"; done; printf 'SECURE_COOKIES=false\n'; } > .env)
up: init
	docker compose up --build -d --wait
seed: init
	docker compose --profile demo run --rm seed
down:
	docker compose down
test:
	go vet ./cmd/... ./internal/...
	go test -race ./cmd/... ./internal/...
	npm run lint
	npm run typecheck
	npm test
e2e:
	npm run e2e
