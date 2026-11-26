# Delivery status

## Implemented and verified locally

- Built the Go binary and both Next.js production applications on Apple Silicon.
- Applied migrations and created the synthetic catalog and three demo accounts in a disposable PostgreSQL 18 database.
- Started each Go service in its own process. Verified PostgreSQL role isolation by attempting a catalog query with the inventory role.
- Ran Go formatting checks, vet, and the race suite against real PostgreSQL. All four top-level tests passed. The 100-customer case produced one stock hold, 99 controlled rejections and zero available units. The saga subtests covered success, decline, timeout, reservation expiry, duplicate delivery and cancellation compensation.
- Passed ESLint, both TypeScript builds, and three Vitest checks, including OpenAPI 3.1 validation.
- Passed five Playwright tests against local production builds with real PostgreSQL, RabbitMQ 4.2 and Redis 8. Verified registration, login, buyer and seller isolation, SKU creation, successful checkout, decline and stock return, checkout key replay, refund uniqueness, cache invalidation and live response contracts.
- Verified asynchronous notification records for order creation, confirmation, cancellation and both payment outcomes.
- Inspected the storefront and admin screenshots and checked the mobile storefront for horizontal overflow.
- Validated the default, demo and monitoring Compose configuration using the Compose CLI.

## Apple Silicon Docker verification — 2026-11-26

- Installed and launched official ARM64 Docker Desktop 4.100.1. Verified Engine 29.9.3 on Linux ARM64 and Compose v5.7.1.
- Built all application images with `make up` and the seed image with `make seed`. Verified 12 healthy running services, a successful one-shot migration, and Linux ARM64 images throughout the running stack.
- Ran seed twice and reran migration. The database still held three migration entries, 20 seed products and three demo accounts before browser tests.
- Confirmed HTTP 200 for the storefront, admin, Swagger and OpenAPI endpoints. Opened Swagger in Chrome and verified that it rendered the CommerceHub API definition.
- Passed all four Go test groups and five saga subtests with the race detector in a Linux ARM64 test container connected to an isolated database on the Compose PostgreSQL service. The 100-customer test produced one hold, 99 rejections and zero available units.
- Passed all five Playwright cases on the Compose stack. Clean npm install, ESLint, TypeScript, three Vitest cases, and both Next.js production builds also passed.
- Stopped RabbitMQ briefly and submitted a synthetic declined checkout. PostgreSQL held one unpublished order event while the broker was down. On recovery the event was published, the order moved to FAILED, the original stock quantity was restored, and both notification records arrived.
- The first Compose start waited for macOS folder access on the PostgreSQL initialization-script bind mount, then completed after approval. Fixed the Makefile so a newly created `.env` gets mode 600 and verified that a second init preserves its contents. The local `.env` is ignored by Git and absent from the index.
- Validated the workflow locally with actionlint. GitHub-hosted CI and the optional k6 probes remain unrun.

Email delivery, distributed tracing, DLQ replay, retention and reconciliation jobs, and mixed-order seller fulfillment remain extensions. See README for demo limitations.
