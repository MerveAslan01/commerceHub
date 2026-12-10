# CommerceHub

CommerceHub is a local e-commerce reference implementation with a customer storefront, a seller and admin console, and a Go backend. It demonstrates transaction boundaries across separately deployed services, stock contention in PostgreSQL, RabbitMQ message redelivery, and payment compensation.

## Run locally

Requirements are Docker Engine with Docker Compose, Make, and OpenSSL. The build uses multi-architecture Go, Node.js, PostgreSQL, Redis, and RabbitMQ images. On Apple Silicon, launch Docker Desktop and confirm that `docker version` shows a running server before starting. If Docker Desktop requests macOS access to the folder containing this checkout, allow it so PostgreSQL can read its initialization script.

```sh
make up
make seed
```

`make up` generates a gitignored `.env` with owner-only permissions, builds the images, runs migrations, and waits for service health checks. `make seed` creates 20 synthetic products and demo accounts. Seed is opt-in and repeatable.

| Interface | Local URL |
| --- | --- |
| Storefront | http://localhost:3000 |
| Operations | http://localhost:3001 |
| API and Swagger UI | http://localhost:8080/docs |
| OpenAPI 3.1 | http://localhost:8080/openapi.json |

| Account | Login |
| --- | --- |
| Customer | customer@commercehub.test |
| Seller | seller@commercehub.test |
| Administrator | admin@commercehub.test |

All three accounts use `DEMO_PASSWORD` from the generated local `.env`. Run `sed -n 's/^DEMO_PASSWORD=//p' .env` locally to read it. The storefront supports registration, browsing and filtering, a persistent cart, customer favorites, checkout, order history, cancellation, and account settings. Operations provides scoped products and inventory, order details, fulfillment, and recent-order analytics. Administrators can also access customer records, payment history, and category management.

Use the simulated payment selector at checkout to approve, decline, or time out. The confirmation page follows the asynchronous order state. A decline or timeout returns held stock. Cancelling a confirmed order triggers stock return and a simulated refund.

## Screenshots

![CommerceHub storefront](docs/screenshots/storefront.png)

![CommerceHub operations](docs/screenshots/operations.png)

## Architecture

```mermaid
flowchart LR
    Storefront --> Gateway
    Operations --> Gateway
    Gateway --> Redis
    Gateway --> Identity
    Gateway --> Catalog
    Gateway --> Orders
    Gateway --> Inventory
    Gateway --> Payments
    Orders -->|price quote| Catalog
    Catalog --> RabbitMQ
    Orders <--> RabbitMQ
    Inventory <--> RabbitMQ
    Payments <--> RabbitMQ
    RabbitMQ --> Notifications
```

One Go executable runs in seven process modes. Compose deploys each mode separately. PostgreSQL hosts six owned schemas, with database roles limiting access to the owning schema. Migrations and demo seeding use a separate owner connection.

| Service | Responsibility |
| --- | --- |
| Gateway | Route versioned HTTP APIs and apply Redis-backed login and registration limits |
| Identity | Accounts, short-lived JWT access cookies, rotating refresh sessions, RBAC |
| Catalog | Categories, seller products, SKU variants, prices, and authoritative checkout quotes |
| Inventory | Stock levels, reservations, expiry, atomic multi-SKU updates, and movement history |
| Orders | Idempotent order creation, price snapshots, state transitions, and saga coordination |
| Payments | Simulated outcomes, uniqueness per order, and idempotent refunds |
| Notifications | Asynchronous local delivery records |

See [architecture](docs/architecture.md), [database and ER diagram](docs/database.md), [events](docs/events.md), [saga](docs/saga.md), and [decisions](docs/decisions.md).

## Engineering details

- Go 1.27, Chi, pgx, PostgreSQL 18, RabbitMQ 4.2, Redis 8, and Prometheus.
- Next.js 16 App Router, React 19, TypeScript, Tailwind CSS, TanStack Query, Zustand, React Hook Form, Zod, and Lucide.
- Inventory uses a conditional PostgreSQL update, stable SKU lock ordering, and a savepoint for all-or-nothing reservation. A real database race test submits 100 simultaneous attempts for one unit.
- Each service commits its business write and outgoing event in one transaction. Publishers wait for broker confirms. Consumers commit inbox deduplication and domain changes before acknowledgment. This is an at-least-once design.
- Order replay uses the customer, idempotency key, and normalized request hash. The payment table uses the order ID as its unique charge identity.
- Prices and totals use integer USD cents. Checkout uses the catalog quote as the server-authoritative price snapshot.
- Bcrypt, strict cookies, CSRF headers, refresh-family reuse detection, parameterized SQL, and resource ownership checks are covered in [security](docs/security.md).
- JSON service logs correlate HTTP requests and saga events. Add the `monitoring` Compose profile to collect the HTTP request counters in Prometheus on port 9090.

## Development and testing

```sh
npm ci
make test
npm run build
npx playwright install chromium

# Start and seed the Compose environment first
set -a
. ./.env
set +a
make e2e
```

`make test` runs Go vet, Go race tests, ESLint, TypeScript checks, frontend tests, and OpenAPI validation. Set `TEST_DATABASE_URL` to an isolated database with the migrations applied to include the PostgreSQL integration tests. The Playwright suite exercises both production frontends and the running backend. [GitHub Actions](https://github.com/MerveAslan01/commerceHub/actions/workflows/ci.yml) covers migrations, race tests, dependency scans, builds, Compose startup, and Playwright. See [testing](docs/testing.md) and [API usage](docs/api.md).

## Known limitations and future improvements

- The simulator records timeout as a deterministic provider result. The separate reservation expiry path covers delayed or missing messages.
- Cancellation is allowed after confirmation and before fulfillment. A seller may complete an order only when all lines belong to that seller. Per-seller fulfillment of mixed orders is a future extension.
- Notifications are persisted locally. An email adapter, reconciliation runner, DLQ replay tooling, and outbox retention jobs are future work.
- The storefront uses representative generated category photography for seed products. Shipping, tax, addresses, and card capture are outside this local simulator.
- Catalog search uses bounded pagination and PostgreSQL substring matching. Redis serves authentication rate limits and caches public categories and product details. Product cache entries expire after 60 seconds and successful updates invalidate the previous generation. Richer search relevance and cursor pagination are future work.
- Analytics show at most 100 recent visible orders. The deployment is single-node and intended for local use. Distributed tracing, alerting, HA, and disaster recovery remain extensions.

## Release checklist

- Review `.gitignore` and confirm that `.env`, Docker data, build caches, and browser traces are absent from staged files.
- Run the Compose, Go, npm, and Playwright checks from a clean checkout.
- Review the screenshots and documentation against the actual demo.
- Review third-party notices before redistributing built artifacts.

## License

CommerceHub is available under the [MIT license](LICENSE). See [third-party licenses and assets](docs/third-party.md).
