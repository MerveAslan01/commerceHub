# REST API

The OpenAPI 3.1 contract in `packages/contracts/openapi.json` is served at `/openapi.json` and rendered via Swagger UI at `/docs`. The UI loads its renderer from a CDN. The contract and API are usable offline.

Objects and arrays are returned as JSON. Errors return `error` and, on domain responses, `requestId`. Responses include `X-Request-Id` on domain routes. Authentication uses cookies. Mutating HTTP requests require `X-Commerce-Action: 1`. JSON requests use `Content-Type: application/json`.

```sh
curl 'http://localhost:8080/api/v1/products?category=electronics&sort=price&limit=10&offset=0'
```

For an authenticated customer, place an order with an idempotency key unique to that checkout. A 201 response contains the order ID and Location. Replaying the same customer, key and normalized request returns 200 and the same ID. Reusing the key for a different request returns 409.

```json
{"items":[{"sku":"CH-01","quantity":1}],"scenario":"success"}
```

```json
{"id":"58420937-33ee-421b-b3c3-b2a215a93919"}
```

Poll `GET /api/v1/orders/{id}` for the eventual state. Payment simulation is driven by the saga and has an admin read endpoint. SKU IDs are immutable. Product updates can add variants, change labels and prices, or deactivate the product.
