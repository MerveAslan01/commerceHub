package commerce

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const testKey = "an-isolated-test-key-at-least-32-bytes"

func TestHTTPRejectsBadJSONAndUnauthorized(t *testing.T) {
	handler := API{Store: Store{Domain: "identity"}, Key: []byte(testKey)}.Router()
	for _, tc := range []struct {
		path, method, body string
		csrf               bool
		want               int
	}{
		{"/api/v1/auth/me", "GET", "", false, 401},
		{"/api/v1/auth/login", "POST", "{}", false, 403},
		{"/api/v1/auth/register", "POST", `{"email":"x@y.test","password":"short"}`, true, 400},
		{"/api/v1/auth/register", "POST", `{"email":"x@y.test","role":"ADMIN"}`, true, 400},
		{"/api/v1/auth/register", "POST", `{} {}`, true, 400},
	} {
		request := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
		request.Header.Set("Content-Type", "application/json")
		if tc.csrf {
			request.Header.Set("X-Commerce-Action", "1")
		}
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, request)
		if recorder.Code != tc.want {
			t.Errorf("%s %s got %d, want %d", tc.method, tc.path, recorder.Code, tc.want)
		}
	}
}
func database(t *testing.T) *pgxpool.Pool {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is required for PostgreSQL integration")
	}
	db, err := pgxpool.New(t.Context(), url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	if err = db.Ping(t.Context()); err != nil {
		t.Fatal(err)
	}
	return db
}
func uuid(t *testing.T, db *pgxpool.Pool) string {
	t.Helper()
	var id string
	if err := db.QueryRow(t.Context(), "SELECT gen_random_uuid()").Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}
func event(t *testing.T, db *pgxpool.Pool, kind string, p Payload) Event {
	return Event{ID: uuid(t, db), Kind: kind, Version: 1, Payload: p}
}
func consume(t *testing.T, s Store, e Event) {
	t.Helper()
	if err := s.Consume(t.Context(), e); err != nil {
		t.Fatalf("%s %s: %v", s.Domain, e.Kind, err)
	}
}
func queryInt(t *testing.T, db *pgxpool.Pool, sql string, args ...any) int {
	t.Helper()
	var got int
	if err := db.QueryRow(t.Context(), sql, args...).Scan(&got); err != nil {
		t.Fatal(err)
	}
	return got
}
func TestPostgresStockHundredBuyers(t *testing.T) {
	db := database(t)
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	sku, owner, productID := uuid(t, db), uuid(t, db), uuid(t, db)
	for _, statement := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO inventory.stock VALUES($1,$2,1)`, []any{sku, owner}},
		{`INSERT INTO catalog.categories VALUES('race-fixture','Race fixture') ON CONFLICT DO NOTHING`, nil},
		{`INSERT INTO catalog.products(id,seller_id,category,name) VALUES($1,$2,'race-fixture','Single-unit fixture')`, []any{productID, owner}},
		{`INSERT INTO catalog.variants VALUES($1,$2,'Standard',2000)`, []any{sku, productID}},
	} {
		if _, err := db.Exec(ctx, statement.sql, statement.args...); err != nil {
			t.Fatal(err)
		}
	}
	catalog := httptest.NewServer(API{Store: Store{"catalog", db}, Key: []byte(testKey)}.Router())
	t.Cleanup(catalog.Close)
	orders := API{Store: Store{"orders", db}, Key: []byte(testKey), Client: catalog.Client(), CatalogURL: catalog.URL}.Router()
	const clients = 100
	tokens := make([]string, clients)
	for i := range tokens {
		id := uuid(t, db)
		token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims{Role: "CUSTOMER", Email: id + "@commercehub.test",
			RegisteredClaims: jwt.RegisteredClaims{Issuer: "commercehub", Subject: id, ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Minute))}})
		var err error
		tokens[i], err = token.SignedString([]byte(testKey))
		if err != nil {
			t.Fatal(err)
		}
	}
	startHTTP := make(chan struct{})
	orderIDs := make(chan string, clients)
	failures := make(chan error, clients)
	var wg sync.WaitGroup
	for _, token := range tokens {
		wg.Go(func() {
			<-startHTTP
			req := httptest.NewRequestWithContext(ctx, "POST", "/api/v1/orders", strings.NewReader(fmt.Sprintf(`{"items":[{"sku":%q,"quantity":1}]}`, sku)))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("X-Commerce-Action", "1")
			req.Header.Set("Idempotency-Key", "one-order-per-customer")
			req.AddCookie(&http.Cookie{Name: "access", Value: token})
			rr := httptest.NewRecorder()
			orders.ServeHTTP(rr, req)
			if rr.Code != 201 {
				failures <- fmt.Errorf("order status %d: %s", rr.Code, rr.Body)
				return
			}
			var receipt struct {
				ID string `json:"id"`
			}
			if err := json.Unmarshal(rr.Body.Bytes(), &receipt); err != nil {
				failures <- err
				return
			}
			orderIDs <- receipt.ID
		})
	}
	close(startHTTP)
	wg.Wait()
	close(orderIDs)
	close(failures)
	for err := range failures {
		t.Error(err)
	}
	if t.Failed() {
		return
	}
	var requests []Event
	for id := range orderIDs {
		requests = append(requests, fromOutbox(t, Store{"orders", db}, "OrderCreated", id))
	}
	if len(requests) != clients {
		t.Fatalf("got %d pending orders, want %d", len(requests), clients)
	}

	startReserve := make(chan struct{})
	reservationErrors := make(chan error, clients)
	inventory := Store{Domain: "inventory", DB: db}
	for _, request := range requests {
		wg.Go(func() {
			<-startReserve
			reservationErrors <- inventory.Consume(ctx, request)
		})
	}
	close(startReserve)
	wg.Wait()
	close(reservationErrors)
	for err := range reservationErrors {
		if err != nil {
			t.Error(err)
		}
	}
	for _, check := range []struct {
		query string
		want  int
	}{
		{`SELECT available FROM inventory.stock WHERE sku=$1`, 0},
		{`SELECT count(*) FROM inventory.reservations WHERE status='HELD' AND items @> jsonb_build_array(jsonb_build_object('sku',$1::text))`, 1},
		{`SELECT count(*) FROM inventory.reservations WHERE status='REJECTED' AND items @> jsonb_build_array(jsonb_build_object('sku',$1::text))`, 99},
		{`SELECT count(*) FROM inventory.movements WHERE sku=$1 AND delta=-1`, 1},
	} {
		if got := queryInt(t, db, check.query, sku); got != check.want {
			t.Errorf("%s got %d, want %d", check.query, got, check.want)
		}
	}
}
func fromOutbox(t *testing.T, s Store, kind, order string) Event {
	t.Helper()
	e := Event{Kind: kind, Version: 1}
	err := s.DB.QueryRow(t.Context(), "SELECT id,payload FROM "+s.Domain+".outbox WHERE kind=$1 AND payload->>'orderId'=$2", kind, order).Scan(&e.ID, &e.Payload)
	if err != nil {
		t.Fatal(err)
	}
	return e
}
func TestPostgresSagaAndDeduplication(t *testing.T) {
	db := database(t)
	for _, scenario := range []string{"success", "failure", "timeout", "expired", "cancel"} {
		t.Run(scenario, func(t *testing.T) {
			inventory, orders, payments := Store{"inventory", db}, Store{"orders", db}, Store{"payments", db}
			sku, id := uuid(t, db), uuid(t, db)
			ctx := t.Context()
			if _, err := db.Exec(ctx, `INSERT INTO inventory.stock VALUES($1,gen_random_uuid(),1)`, sku); err != nil {
				t.Fatal(err)
			}
			simulation := scenario
			if scenario == "expired" || scenario == "cancel" {
				simulation = "success"
			}
			if _, err := db.Exec(ctx, `INSERT INTO orders.orders VALUES($1,gen_random_uuid(),'test@commercehub.test','test-key','test',2000,'PENDING',$2,now())`, id, simulation); err != nil {
				t.Fatal(err)
			}
			p := Payload{OrderID: id, Items: []Item{{SKU: sku, Quantity: 1}}, Total: 2000, Scenario: simulation}
			create := event(t, db, "OrderCreated", p)
			consume(t, inventory, create)
			consume(t, inventory, create)
			consume(t, orders, fromOutbox(t, inventory, "StockReserved", id))
			requested := fromOutbox(t, orders, "PaymentRequested", id)
			consume(t, payments, requested)
			consume(t, payments, requested)
			consume(t, payments, event(t, db, "PaymentRequested", p))
			kind, state, available := "PaymentFailed", "FAILED", 1
			if scenario == "success" || scenario == "cancel" || scenario == "expired" {
				kind = "PaymentSucceeded"
			}
			pay := fromOutbox(t, payments, kind, id)
			if scenario == "expired" {
				if _, err := db.Exec(ctx, `UPDATE inventory.reservations SET expires_at='1970-01-01 00:00:00+00' WHERE order_id=$1`, id); err != nil {
					t.Fatal(err)
				}
				if err := inventory.Expire(ctx); err != nil {
					t.Fatal(err)
				}
				expired := fromOutbox(t, inventory, "StockExpired", id)
				consume(t, orders, expired)
				consume(t, payments, expired)
				consume(t, inventory, pay)
			} else {
				consume(t, inventory, pay)
				consume(t, inventory, pay)
				stockEvent := "StockReleased"
				if kind == "PaymentSucceeded" {
					stockEvent, state, available = "StockCommitted", "CONFIRMED", 0
				}
				consume(t, orders, fromOutbox(t, inventory, stockEvent, id))
				if scenario == "cancel" {
					e := event(t, db, "OrderCancelled", p)
					consume(t, inventory, e)
					consume(t, inventory, e)
					consume(t, payments, e)
					consume(t, payments, e)
					available = 1
				}
			}
			var got string
			if err := db.QueryRow(ctx, `SELECT status FROM orders.orders WHERE id=$1`, id).Scan(&got); err != nil || got != state {
				t.Fatalf("order state %q, want %q, err=%v", got, state, err)
			}
			if got := queryInt(t, db, `SELECT available FROM inventory.stock WHERE sku=$1`, sku); got != available {
				t.Errorf("stock=%d want %d", got, available)
			}
			if got := queryInt(t, db, `SELECT count(*) FROM payments.payments WHERE order_id=$1`, id); got != 1 {
				t.Errorf("payments=%d want 1", got)
			}
			refunds := 0
			if scenario == "expired" || scenario == "cancel" {
				refunds = 1
			}
			if got := queryInt(t, db, `SELECT count(*) FROM payments.refunds WHERE order_id=$1`, id); got != refunds {
				t.Errorf("refunds=%d want %d", got, refunds)
			}
		})
	}
}
func TestPostgresRefreshReuseAndRBAC(t *testing.T) {
	db := database(t)
	identity := API{Store: Store{"identity", db}, Key: []byte(testKey)}.Router()
	catalog := API{Store: Store{"catalog", db}, Key: []byte(testKey)}.Router()
	call := func(handler http.Handler, method, path string, body any, cookies ...*http.Cookie) *httptest.ResponseRecorder {
		t.Helper()
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(method, path, strings.NewReader(string(raw)))
		req.Header.Set("X-Commerce-Action", "1")
		req.Header.Set("Content-Type", "application/json")
		for _, c := range cookies {
			req.AddCookie(c)
		}
		rr := httptest.NewRecorder()
		handler.ServeHTTP(rr, req)
		return rr
	}
	credentials := map[string]string{"email": fmt.Sprintf("%s@commercehub.test", uuid(t, db)), "password": "random-test-password"}
	if rr := call(identity, "POST", "/api/v1/auth/register", credentials); rr.Code != 201 {
		t.Fatalf("register %d %s", rr.Code, rr.Body)
	}
	login := call(identity, "POST", "/api/v1/auth/login", credentials)
	if login.Code != 200 {
		t.Fatalf("login %d %s", login.Code, login.Body)
	}
	original := login.Result().Cookies()
	if rr := call(catalog, "GET", "/api/v1/manage/products", nil, original...); rr.Code != 403 {
		t.Fatalf("customer reached seller API: %d", rr.Code)
	}
	rotated := call(identity, "POST", "/api/v1/auth/refresh", nil, original...)
	if rotated.Code != 200 {
		t.Fatalf("refresh %d %s", rotated.Code, rotated.Body)
	}
	if rr := call(identity, "POST", "/api/v1/auth/refresh", nil, original...); rr.Code != 401 {
		t.Fatalf("reused refresh %d", rr.Code)
	}
	if rr := call(identity, "POST", "/api/v1/auth/refresh", nil, rotated.Result().Cookies()...); rr.Code != 401 {
		t.Fatalf("family survived reuse %d", rr.Code)
	}
}
