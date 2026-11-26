# Order saga

Orders coordinates the next payment command. Inventory owns reservation disposition and reports when stock is actually committed or returned. This keeps the order state aligned with compensating updates while each step remains local to its service.

```mermaid
sequenceDiagram
    participant C as Customer
    participant O as Orders
    participant I as Inventory
    participant P as Payments
    C->>O: POST order with idempotency key
    O-->>I: OrderCreated
    I-->>O: StockReserved
    O-->>P: PaymentRequested
    alt Payment succeeds before expiry
      P-->>I: PaymentSucceeded
      I-->>O: StockCommitted
      O->>O: PAID then CONFIRMED
    else Decline or simulated timeout
      P-->>I: PaymentFailed
      I-->>O: StockReleased
      O->>O: FAILED
    end
```

Insufficient stock emits `StockRejected` and the order becomes failed without payment. Expiry atomically releases held stock and emits `StockExpired`. Payments serializes expiry cancellation and initiation by order ID. If payment already succeeded, expiry records one refund. If expiry reaches Payments first, a cancellation marker prevents initiation. A success delivered after expiry cannot commit the reservation.

Confirmation allows exactly one terminal customer cancellation or fulfillment decision under the order row lock. `OrderCancelled` asynchronously restores committed inventory and refunds a successful simulation. Cancellation and expiry compensation both tolerate duplicate deliveries.
