package commerce

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

var transitions = map[string][]string{
	"PENDING":         {"STOCK_RESERVED", "FAILED"},
	"STOCK_RESERVED":  {"PAYMENT_PENDING", "FAILED"},
	"PAYMENT_PENDING": {"PAID", "FAILED"},
	"PAID":            {"CONFIRMED"},
	"CONFIRMED":       {"COMPLETED", "CANCELLED"},
}

func updateOrder(ctx context.Context, tx pgx.Tx, id, from, to string) error {
	allowed := false
	for _, candidate := range transitions[from] {
		if candidate == to {
			allowed = true
		}
	}
	if !allowed {
		return errors.New("invalid order transition")
	}
	if _, err := tx.Exec(ctx, `UPDATE orders.orders SET status=$2 WHERE id=$1`, id, to); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `INSERT INTO orders.audit(order_id,status) VALUES($1,$2)`, id, to)
	return err
}
func orderEvent(ctx context.Context, tx pgx.Tx, event Event) error {
	p := event.Payload
	var state string
	if err := tx.QueryRow(ctx, `SELECT status FROM orders.orders WHERE id=$1 FOR UPDATE`, p.OrderID).Scan(&state); err != nil {
		return err
	}
	switch {
	case event.Kind == "StockReserved" && state == "PENDING":
		if err := updateOrder(ctx, tx, p.OrderID, state, "STOCK_RESERVED"); err != nil {
			return err
		}
		if err := updateOrder(ctx, tx, p.OrderID, "STOCK_RESERVED", "PAYMENT_PENDING"); err != nil {
			return err
		}
		return emit(ctx, tx, "orders", "PaymentRequested", p)
	case event.Kind == "StockCommitted" && state == "PAYMENT_PENDING":
		if err := updateOrder(ctx, tx, p.OrderID, state, "PAID"); err != nil {
			return err
		}
		if err := updateOrder(ctx, tx, p.OrderID, "PAID", "CONFIRMED"); err != nil {
			return err
		}
		return emit(ctx, tx, "orders", "OrderConfirmed", p)
	case event.Kind == "StockRejected" && state == "PENDING",
		event.Kind == "StockExpired" && (state == "PENDING" || state == "PAYMENT_PENDING"),
		event.Kind == "StockReleased" && state == "PAYMENT_PENDING":
		return updateOrder(ctx, tx, p.OrderID, state, "FAILED")
	}
	return nil
}
func paymentEvent(ctx context.Context, tx pgx.Tx, event Event) error {
	p := event.Payload
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, p.OrderID); err != nil {
		return err
	}
	if event.Kind != "PaymentRequested" {
		if _, err := tx.Exec(ctx, `INSERT INTO payments.cancelled_orders(order_id) VALUES($1) ON CONFLICT DO NOTHING`, p.OrderID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `WITH changed AS (UPDATE payments.payments SET status='REFUNDED' WHERE order_id=$1 AND status='SUCCESS' RETURNING order_id,amount)
    INSERT INTO payments.refunds(order_id,amount) SELECT order_id,amount FROM changed ON CONFLICT DO NOTHING`, p.OrderID)
		return err
	}
	status, kind := "SUCCESS", "PaymentSucceeded"
	switch p.Scenario {
	case "failure":
		status, kind = "FAILURE", "PaymentFailed"
	case "timeout":
		status, kind = "TIMEOUT", "PaymentFailed"
	}
	result, err := tx.Exec(ctx, `INSERT INTO payments.payments(order_id,amount,status) SELECT $1::uuid,$2::bigint,$3::text WHERE NOT EXISTS(SELECT 1 FROM payments.cancelled_orders WHERE order_id=$1) ON CONFLICT DO NOTHING`, p.OrderID, p.Total, status)
	if err != nil || result.RowsAffected() == 0 {
		return err
	}
	return emit(ctx, tx, "payments", kind, p)
}
