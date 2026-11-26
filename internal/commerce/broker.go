package commerce

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	amqp "github.com/rabbitmq/amqp091-go"
)

const exchange = "commerce.events.v1"

func (s Store) RunBroker(ctx context.Context, url string) {
	for ctx.Err() == nil {
		if err := s.broker(ctx, url); err != nil && ctx.Err() == nil {
			slog.Error("broker loop", "service", s.Domain, "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Second):
		}
	}
}
func (s Store) broker(ctx context.Context, url string) error {
	conn, err := amqp.DialConfig(url, amqp.Config{Dial: amqp.DefaultDial(5 * time.Second)})
	if err != nil {
		return err
	}
	defer conn.Close()
	pub, err := conn.Channel()
	if err != nil {
		return err
	}
	if err = pub.ExchangeDeclare(exchange, "topic", true, false, false, false, nil); err != nil {
		return err
	}
	if err = pub.Confirm(false); err != nil {
		return err
	}
	for domain := range Routes {
		dead := domain + ".dead.v1"
		if _, err = pub.QueueDeclare(dead, true, false, false, false, nil); err != nil {
			return err
		}
		queue := domain + ".events.v1"
		args := amqp.Table{"x-queue-type": "quorum", "x-delivery-limit": int32(5), "x-dead-letter-exchange": "", "x-dead-letter-routing-key": dead}
		if _, err = pub.QueueDeclare(queue, true, false, false, false, args); err != nil {
			return err
		}
		for _, kind := range Routes[domain] {
			if err = pub.QueueBind(queue, kind, exchange, false, nil); err != nil {
				return err
			}
		}
	}
	var deliveries <-chan amqp.Delivery
	if len(Routes[s.Domain]) > 0 {
		sub, err := conn.Channel()
		if err != nil {
			return err
		}
		queue := s.Domain + ".events.v1"
		if err = sub.Qos(1, 0, false); err != nil {
			return err
		}
		deliveries, err = sub.Consume(queue, "", false, false, false, false, nil)
		if err != nil {
			return err
		}
	}
	closed := conn.NotifyClose(make(chan *amqp.Error, 1))
	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-closed:
			return errors.New("broker connection closed")
		case delivery, ok := <-deliveries:
			if !ok {
				return errors.New("consumer closed")
			}
			var event Event
			err := json.Unmarshal(delivery.Body, &event)
			if err != nil || event.Version != 1 {
				if err = delivery.Reject(false); err != nil {
					return err
				}
				continue
			}
			if err = s.Consume(ctx, event); err != nil {
				slog.Error("event processing failed", "service", s.Domain, "event", event.Kind, "correlation_id", event.Payload.OrderID, "error", err)
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-time.After(time.Second):
				}
				if err = delivery.Nack(false, true); err != nil {
					return err
				}
			} else {
				if err = delivery.Ack(false); err != nil {
					return err
				}
				slog.Info("event processed", "service", s.Domain, "event", event.Kind, "correlation_id", event.Payload.OrderID, "request_id", event.Payload.RequestID)
			}
		case <-ticker.C:
			if err = s.publish(ctx, pub); err != nil {
				return err
			}

		}
	}
}

func (s Store) publish(ctx context.Context, ch *amqp.Channel) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return transaction(ctx, s.DB, func(tx pgx.Tx) error {
		event := Event{Version: 1}
		err := tx.QueryRow(ctx, "SELECT id,kind,payload FROM "+s.Domain+".outbox WHERE published_at IS NULL ORDER BY created_at,id LIMIT 1 FOR UPDATE SKIP LOCKED").Scan(&event.ID, &event.Kind, &event.Payload)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		body, err := json.Marshal(event)
		if err != nil {
			return err
		}
		confirm, err := ch.PublishWithDeferredConfirmWithContext(ctx, exchange, event.Kind, false, false, amqp.Publishing{ContentType: "application/json", DeliveryMode: amqp.Persistent, MessageId: event.ID, CorrelationId: event.Payload.OrderID, Body: body})
		if err != nil {
			return err
		}
		ack, err := confirm.WaitContext(ctx)
		if err != nil {
			return err
		}
		if !ack {
			return errors.New("broker rejected event")
		}
		_, err = tx.Exec(ctx, "UPDATE "+s.Domain+".outbox SET published_at=now() WHERE id=$1", event.ID)
		return err
	})
}

func (s Store) RunExpiry(ctx context.Context) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := s.Expire(ctx); err != nil && ctx.Err() == nil {
				slog.Error("reservation expiry failed", "service", s.Domain, "error", err)
			}
		}
	}
}
