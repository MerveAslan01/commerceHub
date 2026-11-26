# Events

An event carries an immutable ID, kind, version and payload. Payloads include the order ID as correlation ID and the initiating HTTP request ID when available. The broker exchange is `commerce.events.v1`.

| Kind | Producer | Subscribers |
| --- | --- | --- |
| VariantCreated | Catalog | Inventory |
| OrderCreated | Orders | Inventory, Notifications |
| StockReserved, StockRejected | Inventory | Orders |
| PaymentRequested | Orders | Payments |
| PaymentSucceeded, PaymentFailed | Payments | Inventory, Notifications |
| StockCommitted, StockReleased, StockCancelled | Inventory | Orders |
| StockExpired | Inventory | Orders, Payments |
| OrderConfirmed | Orders | Notifications |
| OrderCancelled | Orders | Inventory, Payments, Notifications |

An outbox worker locks one unpublished row with `FOR UPDATE SKIP LOCKED`, uses persistent delivery and waits for broker confirmation before recording publication. Every worker declares versioned durable bindings before publishing. An ambiguous broker acknowledgment or database commit can cause duplicate delivery. Inbox insertion is transactional with the consumer mutation, and the consumer acknowledges only after commit. Business uniqueness on reservation and payment keys also protects against semantically repeated events with new IDs.

Consumer errors requeue with a brief delay. Quorum queues enforce a delivery limit and route exhausted deliveries to per-service dead-letter queues. Version mismatches go directly to the dead-letter queue. Compensation and state guards account for which changes may arrive out of order. Monitoring and replay of a DLQ need operational review before retry.
