# PostgreSQL ownership and data model

```mermaid
erDiagram
    USERS ||--o{ SESSIONS : owns
    CATEGORIES ||--o{ PRODUCTS : classifies
    PRODUCTS ||--|{ VARIANTS : offers
    STOCK ||--o{ MOVEMENTS : tracks
    ORDERS ||--|{ ORDER_ITEMS : contains
    ORDERS ||--o{ ORDER_AUDIT : records
    PAYMENTS ||--o| REFUNDS : compensates
    RESERVATIONS {
        uuid order_id PK
        jsonb items
        text status
        timestamptz expires_at
    }
    NOTIFICATION_MESSAGES {
        uuid event_id PK
        uuid order_id
        text kind
    }
```

Constraints within a domain enforce its invariants. IDs and SKUs crossing domains are references managed by API and event contracts. Catalog variants are keyed by SKU. Orders stores a separate immutable item and price snapshot. Inventory keeps a SKU stock row and reserves once per order via a unique key. The stock check constraint and conditional update guard non-negative quantities.

Each schema has an outbox and inbox. Worker reads use partial indexes for unpublished events and expired held reservations. Customer and seller query indexes support bounded pages. FK indexes support variant and item lookup. Amounts use `bigint` in USD cents and quantity limits bound order totals.

Migrations run transactionally under an advisory lock with a migration ledger. Each runtime role receives DML access to its own schema. Seed is a separate owner-level bootstrap operation that initializes related demo rows in one transaction.
