package commerce

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net/http"
	"slices"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/jackc/pgx/v5"
)

type order struct {
	ID        string `json:"id"`
	Total     int64  `json:"total"`
	Status    string `json:"status"`
	CreatedAt string `json:"createdAt"`
	Items     []Item `json:"items"`
}

func (a API) createOrder(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Items []struct {
			SKU      string `json:"sku"`
			Quantity int    `json:"quantity"`
		} `json:"items"`
		Scenario string `json:"scenario"`
	}
	if !read(w, r, &req) {
		return
	}
	key := r.Header.Get("Idempotency-Key")
	if len(key) < 8 || len(key) > 128 || len(req.Items) == 0 || len(req.Items) > 30 {
		problem(w, r, 400, "Invalid order or idempotency key")
		return
	}
	if req.Scenario == "" {
		req.Scenario = "success"
	}
	if !slices.Contains([]string{"success", "failure", "timeout"}, req.Scenario) {
		problem(w, r, 400, "Unknown payment scenario")
		return
	}
	quantity := map[string]int{}
	skus := make([]string, 0, len(req.Items))
	for _, i := range req.Items {
		if !skuPattern.MatchString(i.SKU) || i.Quantity < 1 || i.Quantity > 99 || quantity[i.SKU] != 0 {
			problem(w, r, 400, "Invalid order item")
			return
		}
		quantity[i.SKU] = i.Quantity
		skus = append(skus, i.SKU)
	}
	normalized, _ := json.Marshal([]any{quantity, req.Scenario})
	hash := sha256.Sum256(normalized)
	ctx := r.Context()
	user := actor(r)
	var id string
	var previous []byte
	err := a.DB.QueryRow(ctx, `SELECT id,request_hash FROM orders.orders WHERE customer_id=$1 AND idempotency_key=$2`, user.ID, key).Scan(&id, &previous)
	if err == nil {
		orderReceipt(w, r, id, previous, hash[:], false)
		return
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		failure(w, r, err)
		return
	}
	raw, _ := json.Marshal(skus)
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, a.CatalogURL+"/internal/quote", bytes.NewReader(raw))
	if err != nil {
		failure(w, r, err)
		return
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-Commerce-Action", "1")
	response, err := a.Client.Do(request)
	if err != nil {
		problem(w, r, 503, "Catalog unavailable")
		return
	}
	defer response.Body.Close()
	var items []Item
	if response.StatusCode != 200 || json.NewDecoder(response.Body).Decode(&items) != nil {
		problem(w, r, 503, "Catalog unavailable")
		return
	}
	if len(items) != len(skus) {
		problem(w, r, 409, "An item is no longer available")
		return
	}
	p := Payload{Items: items, Scenario: req.Scenario, RequestID: middleware.GetReqID(ctx)}
	for i := range p.Items {
		item := &p.Items[i]
		item.Quantity = quantity[item.SKU]
		p.Total += item.Price * int64(item.Quantity)
	}
	created := false
	err = transaction(ctx, a.DB, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `INSERT INTO orders.orders(id,customer_id,email,idempotency_key,request_hash,total,status,scenario)
   VALUES(gen_random_uuid(),$1,$2,$3,$4,$5,'PENDING',$6) ON CONFLICT(customer_id,idempotency_key) DO NOTHING RETURNING id`,
			user.ID, user.Email, key, hash[:], p.Total, p.Scenario).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return tx.QueryRow(ctx, `SELECT id,request_hash FROM orders.orders WHERE customer_id=$1 AND idempotency_key=$2`, user.ID, key).Scan(&id, &previous)
		}
		if err != nil {
			return err
		}
		p.OrderID = id
		for _, item := range p.Items {
			if _, err = tx.Exec(ctx, `INSERT INTO orders.items VALUES($1,$2,$3,$4,$5,$6)`, id, item.SKU, item.Seller, item.Name, item.Price, item.Quantity); err != nil {
				return err
			}
		}
		if _, err = tx.Exec(ctx, `INSERT INTO orders.audit(order_id,status) VALUES($1,'PENDING')`, id); err != nil {
			return err
		}
		created = true
		return emit(ctx, tx, "orders", "OrderCreated", p)
	})
	if err != nil {
		failure(w, r, err)
		return
	}
	orderReceipt(w, r, id, previous, hash[:], created)
}
func orderReceipt(w http.ResponseWriter, r *http.Request, id string, old, new []byte, created bool) {
	if !created && !bytes.Equal(old, new) {
		problem(w, r, 409, "Idempotency key has already been used")
		return
	}
	code := 200
	if created {
		code = 201
	}
	w.Header().Set("Location", "/api/v1/orders/"+id)
	reply(w, code, map[string]string{"id": id})
}
func (a API) listOrders(w http.ResponseWriter, r *http.Request) {
	user := actor(r)
	id := chi.URLParam(r, "id")
	limit, offset := pagination(r)
	if id != "" {
		limit, offset = 1, 0
	}
	rows, err := a.DB.Query(r.Context(), `SELECT o.id, SUM(i.price*i.quantity)::bigint,o.status,o.created_at::text,
  jsonb_agg(jsonb_build_object('sku',i.sku,'seller',i.seller_id,'name',i.name,'price',i.price,'quantity',i.quantity) ORDER BY i.sku)
  FROM orders.orders o JOIN orders.items i ON i.order_id=o.id
  WHERE ($1='' OR o.id=NULLIF($1,'')::uuid) AND ($2='ADMIN' OR ($2='CUSTOMER' AND o.customer_id=$3) OR ($2='SELLER' AND i.seller_id=$3))
  GROUP BY o.id ORDER BY o.created_at DESC,o.id LIMIT $4 OFFSET $5`, id, user.Role, user.ID, limit, offset)
	if err != nil {
		failure(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[order])
	if err != nil {
		failure(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if id != "" {
		if len(list) == 0 {
			problem(w, r, 404, "Order not found")
			return
		}
		reply(w, 200, list[0])
		return
	}
	reply(w, 200, list)
}

var errOrderState = errors.New("order is not confirmed")

func (a API) complete(w http.ResponseWriter, r *http.Request) { a.changeOrder(w, r, "COMPLETED") }
func (a API) cancel(w http.ResponseWriter, r *http.Request)   { a.changeOrder(w, r, "CANCELLED") }
func (a API) changeOrder(w http.ResponseWriter, r *http.Request, status string) {
	user := actor(r)
	id := chi.URLParam(r, "id")
	ctx := r.Context()
	err := transaction(ctx, a.DB, func(tx pgx.Tx) error {
		var old string
		var total int64
		err := tx.QueryRow(ctx, `SELECT status,total FROM orders.orders WHERE id=$1 AND (
       $2='ADMIN' OR ($2='CUSTOMER' AND customer_id=$3) OR
       ($2='SELLER' AND $4='COMPLETED' AND EXISTS(SELECT 1 FROM orders.items WHERE order_id=$1 AND seller_id=$3)
        AND NOT EXISTS(SELECT 1 FROM orders.items WHERE order_id=$1 AND seller_id<>$3))
      ) FOR UPDATE`, id, user.Role, user.ID, status).Scan(&old, &total)
		if err != nil {
			return err
		}
		if old == status {
			return nil
		}
		if old != "CONFIRMED" {
			return errOrderState
		}
		if err = updateOrder(ctx, tx, id, old, status); err != nil {
			return err
		}
		if status == "CANCELLED" {
			return emit(ctx, tx, "orders", "OrderCancelled", Payload{OrderID: id, Total: total, RequestID: middleware.GetReqID(ctx)})
		}
		return nil
	})
	if errors.Is(err, errOrderState) {
		problem(w, r, 409, err.Error())
		return
	}
	if err != nil {
		failure(w, r, err)
		return
	}
	w.WriteHeader(204)
}

type stockRow struct {
	SKU       string `json:"sku"`
	Available int    `json:"available"`
}

func (a API) stock(w http.ResponseWriter, r *http.Request) {
	u := actor(r)
	limit, offset := pagination(r)
	rows, err := a.DB.Query(r.Context(), `SELECT sku,available FROM inventory.stock WHERE $1 OR seller_id=$2 ORDER BY sku LIMIT $3 OFFSET $4`, u.Role == "ADMIN", u.ID, limit, offset)
	if err != nil {
		failure(w, r, err)
		return
	}
	result, err := pgx.CollectRows(rows, pgx.RowToStructByPos[stockRow])
	if err != nil {
		failure(w, r, err)
		return
	}
	reply(w, 200, result)
}
func (a API) setStock(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Available *int `json:"available"`
	}
	if !read(w, r, &body) {
		return
	}
	if body.Available == nil || *body.Available < 0 || *body.Available > 1000000 {
		problem(w, r, 400, "Invalid stock quantity")
		return
	}
	u := actor(r)
	sku := chi.URLParam(r, "sku")
	ctx := r.Context()
	err := transaction(ctx, a.DB, func(tx pgx.Tx) error {
		var old int
		if err := tx.QueryRow(ctx, `SELECT available FROM inventory.stock WHERE sku=$1 AND ($2 OR seller_id=$3) FOR UPDATE`, sku, u.Role == "ADMIN", u.ID).Scan(&old); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE inventory.stock SET available=$2 WHERE sku=$1`, sku, *body.Available); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO inventory.movements(sku,delta,reason) VALUES($1,$2,'ADJUST')`, sku, *body.Available-old)
		return err
	})
	if err != nil {
		failure(w, r, err)
		return
	}
	w.WriteHeader(204)
}

type paymentRow struct {
	OrderID string `json:"orderId"`
	Amount  int64  `json:"amount"`
	Status  string `json:"status"`
}

func (a API) paymentHistory(w http.ResponseWriter, r *http.Request) {
	limit, offset := pagination(r)
	rows, err := a.DB.Query(r.Context(), `SELECT order_id,amount,status FROM payments.payments ORDER BY created_at DESC,order_id LIMIT $1 OFFSET $2`, limit, offset)
	if err != nil {
		failure(w, r, err)
		return
	}
	result, err := pgx.CollectRows(rows, pgx.RowToStructByPos[paymentRow])
	if err != nil {
		failure(w, r, err)
		return
	}
	reply(w, 200, result)
}
