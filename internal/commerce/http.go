package commerce

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/redis/go-redis/v9"
)

type API struct {
	Store
	Key        []byte
	Secure     bool
	CatalogURL string
	Client     *http.Client
	Cache      *redis.Client
}

func reply(w http.ResponseWriter, code int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(data)
}
func problem(w http.ResponseWriter, r *http.Request, code int, message string) {
	reply(w, code, map[string]any{"error": message, "requestId": middleware.GetReqID(r.Context())})
}
func failure(w http.ResponseWriter, r *http.Request, err error) {
	var dbError *pgconn.PgError
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		problem(w, r, 404, "Resource not found")
	case errors.As(err, &dbError) && dbError.Code == "23505":
		problem(w, r, 409, "Resource already exists")
	case errors.As(err, &dbError) && (strings.HasPrefix(dbError.Code, "22") || dbError.Code == "23503" || dbError.Code == "23514"):
		problem(w, r, 400, "Invalid values")
	default:
		slog.Error("request failed", "request_id", middleware.GetReqID(r.Context()), "error_type", fmt.Sprintf("%T", err))
		problem(w, r, 500, "Request could not be completed")
	}
}
func read(w http.ResponseWriter, r *http.Request, target any) bool {
	media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if media != "application/json" {
		problem(w, r, 415, "Expected application/json")
		return false
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32768))
	decoder.DisallowUnknownFields()
	if decoder.Decode(target) != nil || decoder.Decode(new(any)) != io.EOF {
		problem(w, r, 400, "Invalid JSON payload")
		return false
	}
	return true
}
func pagination(r *http.Request) (limit, offset int) {
	limit, err := strconv.Atoi(r.URL.Query().Get("limit"))
	if err != nil || limit < 1 || limit > 100 {
		limit = 24
	}
	offset, err = strconv.Atoi(r.URL.Query().Get("offset"))
	if err != nil || offset < 0 || offset > 10000 {
		offset = 0
	}
	return
}
func (a API) Router() http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.RequestID, middleware.Recoverer)
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("X-Request-Id", middleware.GetReqID(r.Context()))
			if r.Method != "GET" && r.Method != "HEAD" && r.Header.Get("X-Commerce-Action") != "1" {
				problem(w, r, 403, "Missing CSRF protection header")
				return
			}
			next.ServeHTTP(w, r)
		})
	})
	r.Get("/healthz", func(w http.ResponseWriter, r *http.Request) { reply(w, 200, map[string]string{"status": "ok"}) })
	r.Get("/readyz", func(w http.ResponseWriter, r *http.Request) {
		if a.DB.Ping(r.Context()) != nil {
			problem(w, r, 503, "Database unavailable")
			return
		}
		reply(w, 200, map[string]string{"status": "ready"})
	})
	switch a.Domain {
	case "identity":
		r.Post("/api/v1/auth/register", a.register)
		r.Post("/api/v1/auth/login", a.login)
		r.Post("/api/v1/auth/refresh", a.refresh)
		r.Post("/api/v1/auth/logout", a.logout)
		r.Get("/api/v1/auth/me", a.require(a.me))
		r.Post("/api/v1/auth/password", a.require(a.password))
		r.Get("/api/v1/auth/customers", a.require(a.customers, "ADMIN"))
	case "catalog":
		r.Get("/api/v1/products", a.products)
		r.Get("/api/v1/products/{id}", a.product)
		r.Get("/api/v1/favorites", a.require(a.favorites, "CUSTOMER"))
		r.Get("/api/v1/favorites/{id}", a.require(a.favoriteStatus, "CUSTOMER"))
		r.Put("/api/v1/favorites/{id}", a.require(a.saveFavorite, "CUSTOMER"))
		r.Delete("/api/v1/favorites/{id}", a.require(a.removeFavorite, "CUSTOMER"))
		r.Get("/api/v1/categories", a.categories)
		r.Put("/api/v1/categories/{slug}", a.require(a.category, "ADMIN"))
		r.Get("/api/v1/manage/products", a.require(a.products, "SELLER", "ADMIN"))
		r.Get("/api/v1/manage/products/{id}", a.require(a.managedProduct, "SELLER", "ADMIN"))
		r.Post("/api/v1/manage/products", a.require(a.saveProduct, "SELLER", "ADMIN"))
		r.Put("/api/v1/manage/products/{id}", a.require(a.saveProduct, "SELLER", "ADMIN"))
		r.Post("/internal/quote", a.quote)
	case "orders":
		r.Post("/api/v1/orders", a.require(a.createOrder, "CUSTOMER"))
		r.Get("/api/v1/orders", a.require(a.listOrders))
		r.Get("/api/v1/orders/{id}", a.require(a.listOrders))
		r.Post("/api/v1/orders/{id}/complete", a.require(a.complete, "ADMIN", "SELLER"))
		r.Post("/api/v1/orders/{id}/cancel", a.require(a.cancel, "CUSTOMER", "ADMIN"))
	case "inventory":
		r.Get("/api/v1/inventory", a.require(a.stock, "SELLER", "ADMIN"))
		r.Put("/api/v1/inventory/{sku}", a.require(a.setStock, "SELLER", "ADMIN"))
	case "payments":
		r.Get("/api/v1/payments", a.require(a.paymentHistory, "ADMIN"))
	}
	return r
}
