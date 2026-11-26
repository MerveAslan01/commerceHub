package commerce

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var Domains = []string{"identity", "catalog", "inventory", "orders", "payments", "notifications"}

type Item struct {
	SKU      string `json:"sku"`
	Seller   string `json:"seller,omitempty"`
	Name     string `json:"name,omitempty"`
	Price    int64  `json:"price,omitempty"`
	Quantity int    `json:"quantity"`
}
type Payload struct {
	OrderID   string `json:"orderId,omitempty"`
	Items     []Item `json:"items,omitempty"`
	Total     int64  `json:"total,omitempty"`
	Scenario  string `json:"scenario,omitempty"`
	RequestID string `json:"requestId,omitempty"`
}
type Event struct {
	ID      string  `json:"id"`
	Kind    string  `json:"kind"`
	Version int     `json:"version"`
	Payload Payload `json:"payload"`
}
type Store struct {
	Domain string
	DB     *pgxpool.Pool
}

func transaction(ctx context.Context, db *pgxpool.Pool, fn func(pgx.Tx) error) error {
	return pgx.BeginFunc(ctx, db, fn)
}
func emit(ctx context.Context, tx pgx.Tx, domain, kind string, payload Payload) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, "INSERT INTO "+domain+".outbox(kind,payload) VALUES($1,$2)", kind, raw)
	return err
}

var Routes = map[string][]string{
	"inventory":     {"VariantCreated", "OrderCreated", "PaymentSucceeded", "PaymentFailed", "OrderCancelled"},
	"payments":      {"PaymentRequested", "StockExpired", "OrderCancelled"},
	"orders":        {"StockReserved", "StockRejected", "StockCommitted", "StockReleased", "StockExpired", "StockCancelled"},
	"notifications": {"OrderCreated", "PaymentSucceeded", "PaymentFailed", "OrderCancelled", "OrderConfirmed"},
}

func (s Store) Consume(ctx context.Context, event Event) error {
	if event.Version != 1 || !slices.Contains(Routes[s.Domain], event.Kind) {
		return fmt.Errorf("unsupported event %s version %d", event.Kind, event.Version)
	}
	p := event.Payload
	if event.Kind == "VariantCreated" {
		if len(p.Items) != 1 || !skuPattern.MatchString(p.Items[0].SKU) || p.Items[0].Seller == "" {
			return errors.New("invalid variant event")
		}
	} else if p.OrderID == "" {
		return errors.New("missing event order ID")
	}
	if event.Kind == "OrderCreated" {
		if len(p.Items) == 0 || len(p.Items) > 30 {
			return errors.New("invalid reservation items")
		}
		for _, item := range p.Items {
			if item.Quantity < 1 || item.Quantity > 99 {
				return errors.New("invalid reservation quantity")
			}
		}
	}
	return transaction(ctx, s.DB, func(tx pgx.Tx) error {
		result, err := tx.Exec(ctx, "INSERT INTO "+s.Domain+".inbox(event_id) VALUES($1) ON CONFLICT DO NOTHING", event.ID)
		if err != nil || result.RowsAffected() == 0 {
			return err
		}
		switch s.Domain {
		case "inventory":
			return inventoryEvent(ctx, tx, event)
		case "orders":
			return orderEvent(ctx, tx, event)
		case "payments":
			return paymentEvent(ctx, tx, event)
		case "notifications":
			_, err = tx.Exec(ctx, "INSERT INTO notifications.messages(event_id,order_id,kind) VALUES($1,$2,$3)", event.ID, event.Payload.OrderID, event.Kind)
			return err
		default:
			return errors.New("missing consumer")
		}
	})
}
