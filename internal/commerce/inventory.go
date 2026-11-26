package commerce

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
)

var ErrUnavailable = errors.New("insufficient stock")

func reserve(ctx context.Context, tx pgx.Tx, p Payload) error {
	created, err := tx.Exec(ctx, `INSERT INTO inventory.reservations(order_id,items,status,expires_at,request_id)
  VALUES($1,$2,'HELD',now()+interval '5 minutes',$3) ON CONFLICT DO NOTHING`, p.OrderID, p.Items, p.RequestID)
	if err != nil || created.RowsAffected() == 0 {
		return err
	}
	err = pgx.BeginFunc(ctx, tx, func(nested pgx.Tx) error {
		items := slices.Clone(p.Items)
		slices.SortFunc(items, func(a, b Item) int { return strings.Compare(a.SKU, b.SKU) })
		for _, item := range items {
			result, err := nested.Exec(ctx, `UPDATE inventory.stock SET available=available-$2 WHERE sku=$1 AND available >= $2`, item.SKU, item.Quantity)
			if err != nil {
				return err
			}
			if result.RowsAffected() == 0 {
				return ErrUnavailable
			}
			if _, err = nested.Exec(ctx, `INSERT INTO inventory.movements(sku,order_id,delta,reason) VALUES($1,$2,$3,'RESERVE')`, item.SKU, p.OrderID, -item.Quantity); err != nil {
				return err
			}
		}
		return nil
	})
	if errors.Is(err, ErrUnavailable) {
		if _, err = tx.Exec(ctx, `UPDATE inventory.reservations SET status='REJECTED' WHERE order_id=$1`, p.OrderID); err != nil {
			return err
		}
		return emit(ctx, tx, "inventory", "StockRejected", p)
	}
	if err != nil {
		return err
	}
	return emit(ctx, tx, "inventory", "StockReserved", p)
}

func settleStock(ctx context.Context, tx pgx.Tx, p Payload, kind string) error {
	var items []Item
	status := "RELEASED"
	if kind == "StockCommitted" {
		status = "COMMITTED"
	}
	err := tx.QueryRow(ctx, `UPDATE inventory.reservations SET status=$2 WHERE order_id=$1 AND ((status='HELD' AND ($2<>'COMMITTED' OR expires_at>clock_timestamp())) OR ($3 AND status='COMMITTED')) RETURNING items`, p.OrderID, status, kind == "StockCancelled").Scan(&items)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if status == "RELEASED" {
		slices.SortFunc(items, func(a, b Item) int { return strings.Compare(a.SKU, b.SKU) })
		for _, item := range items {
			if _, err = tx.Exec(ctx, `UPDATE inventory.stock SET available=available+$2 WHERE sku=$1`, item.SKU, item.Quantity); err != nil {
				return err
			}
			if _, err = tx.Exec(ctx, `INSERT INTO inventory.movements(sku,order_id,delta,reason) VALUES($1,$2,$3,$4)`, item.SKU, p.OrderID, item.Quantity, kind); err != nil {
				return err
			}
		}
	}
	return emit(ctx, tx, "inventory", kind, p)
}

func inventoryEvent(ctx context.Context, tx pgx.Tx, event Event) error {
	switch event.Kind {
	case "VariantCreated":
		item := event.Payload.Items[0]
		_, err := tx.Exec(ctx, `INSERT INTO inventory.stock(sku,seller_id,available) VALUES($1,$2,0) ON CONFLICT DO NOTHING`, item.SKU, item.Seller)
		return err
	case "OrderCancelled":
		return settleStock(ctx, tx, event.Payload, "StockCancelled")
	case "OrderCreated":
		return reserve(ctx, tx, event.Payload)
	case "PaymentSucceeded":
		return settleStock(ctx, tx, event.Payload, "StockCommitted")
	default:
		return settleStock(ctx, tx, event.Payload, "StockReleased")
	}
}
func (s Store) Expire(ctx context.Context) error {
	return transaction(ctx, s.DB, func(tx pgx.Tx) error {
		var p Payload
		err := tx.QueryRow(ctx, `SELECT order_id, request_id FROM inventory.reservations WHERE status='HELD' AND expires_at<=now() ORDER BY expires_at LIMIT 1 FOR UPDATE SKIP LOCKED`).Scan(&p.OrderID, &p.RequestID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		return settleStock(ctx, tx, p, "StockExpired")
	})
}
