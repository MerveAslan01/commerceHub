# Verification

## Backend

```sh
go vet ./cmd/... ./internal/...
SERVICE=migrate DATABASE_URL="$TEST_DATABASE_URL" go run ./cmd/commercehub
go test -race -count=1 -v ./cmd/... ./internal/...
```

Export `TEST_DATABASE_URL` before running integration tests. Use a disposable PostgreSQL database because tests write stock, reservations, users, orders, payments and event rows. The race test starts checkout with 100 different authenticated customer identities through the actual Go order handler and catalog quote service. It then delivers their saved events to 100 concurrent consumer transactions for one available SKU, verifying one hold and 99 rejections in PostgreSQL. The saga test sends recorded outbox events through real database-backed consumers and checks final state, quantity and refund uniqueness.

## Frontend and full stack

```sh
npm ci
npm run lint
npm run typecheck
npm test
npm run build
npx playwright install chromium
make up
make seed
set -a
. ./.env
set +a
npm run e2e
```

Playwright drives the local applications, real PostgreSQL, Redis and RabbitMQ. The tests create synthetic registrations, check out successfully and unsuccessfully, confirm seller inventory and authorization, verify checkout replay and refund uniqueness, check category cache invalidation, and validate live response payloads against the OpenAPI contract. Configure `STOREFRONT_URL` and `ADMIN_URL` to use alternate origins.

## Load probe

`tests/load.js` contains k6 scenarios for parallel order creation and stock list requests. Run against a disposable seeded environment using `ACCESS_COOKIE` for a customer and `OPERATIONS_ACCESS_COOKIE` for a seller or admin, and use `GATEWAY` and `SKU` to target a test instance. The probe creates database records. It reports local measurements only.
