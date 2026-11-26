# Architecture decisions

## ADR 001 — Deployable services in one Go module

Separate process modes let the project demonstrate ownership and infrastructure boundaries while sharing one build toolchain. PostgreSQL schema grants provide isolation with a single local server. Independent instances are a possible later deployment choice.

## ADR 002 — PostgreSQL is authoritative for stock

The stock update checks availability in the write statement, so concurrent workers share a durable concurrency guard. A check constraint prevents negative quantities and a savepoint cancels any earlier SKU decrements when a later line is unavailable. Sorting SKUs gives concurrent reservations a consistent lock order.

## ADR 003 — Choreography with a coordinating orders service

Orders emits the payment command only after it observes a reservation. Inventory reports the final disposition of stock before Orders confirms or fails a purchase. The pattern makes reservation expiry and asynchronous compensation testable with explicit events and local transactions.

## ADR 004 — Idempotence at two boundaries

Clients send a scoped checkout key with a normalized request fingerprint. The payment service uses the order identifier as its uniqueness key. Consumer inbox tables track delivery IDs, which protects domain mutations when an already committed event is redelivered.

## ADR 005 — Local operations

The platform uses synthetic data, a deterministic simulator, and an asynchronous notification journal. Redis rate-limits authentication and caches public categories. Checkout correctness depends on authoritative PostgreSQL state. This scope makes containerized demos self-contained.
