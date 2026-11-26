# Architecture

The Gateway is the public HTTP entry point. Each Next.js app proxies its own `/api` path to the Gateway so browser credentials and CSRF headers stay same-origin. The Gateway dispatches by versioned API prefix. Orders uses a private HTTP endpoint in Catalog to quote active SKUs under an explicit timeout. The central paths use pgx connection pools and request contexts.

Each domain process deploys the same compiled binary with a service-specific mode and DB credential. Logical schema isolation is enforced by PostgreSQL grants. Catalog, Inventory, Orders, Payments and Notifications exchange RabbitMQ events on a versioned topic exchange. PostgreSQL stores transactional state, durable outboxes, consumer deduplication and audit records. Redis enforces a fixed-window limit on login and registration. An outage returns HTTP 503 for those requests while the other routes continue to use their own dependencies. The public category list uses a 30-second read-through cache with a version key that advances after a successful write. A request already loading the previous version can populate only its old cache key. Cache errors fall back to PostgreSQL. A missed invalidation is bounded by the entry TTL.

## Observability

Domain `/readyz` checks PostgreSQL connectivity. Compose waits for the broker before starting domain processes. Gateway startup is ordered after HTTP-facing domains and Redis. Runtime broker reconnection is independent from HTTP readiness so accepted orders can be durably queued during reconnects. JSON logs carry service, HTTP request ID, order correlation ID and event name. An optional Compose profile runs Prometheus.

```sh
docker compose --profile monitoring up -d prometheus
```

## Failure isolation

Unauthenticated users can browse even when Redis is offline. If the catalog quote is unavailable, order creation returns 503 before opening a transaction. If the broker is offline after an order commits, the outbox retains the event and publishes after reconnecting. Inventory expiry runs independently of the broker. Reconciliation and alerts for persistent DLQ entries are operational extensions.
