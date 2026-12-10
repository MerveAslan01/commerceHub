package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"commercehub/internal/commerce"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	"golang.org/x/crypto/bcrypt"
)

func env(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	if err := run(ctx); err != nil {
		slog.Error("startup or shutdown failed", "error", err)
		os.Exit(1)
	}
}
func run(ctx context.Context) error {
	mode := env("SERVICE", "gateway")
	var handler http.Handler
	if mode == "gateway" {
		var err error
		handler, err = gateway()
		if err != nil {
			return err
		}
	} else {
		db, err := pgxpool.New(ctx, os.Getenv("DATABASE_URL"))
		if err != nil {
			return err
		}
		defer db.Close()
		if err = db.Ping(ctx); err != nil {
			return err
		}
		if mode == "migrate" {
			return migrate(ctx, db)
		}
		if mode == "seed" {
			return seed(ctx, db)
		}
		if !slices.Contains(commerce.Domains, mode) {
			return errors.New("unknown service")
		}
		key := os.Getenv("JWT_SECRET")
		if len(key) < 32 {
			return errors.New("JWT_SECRET must contain at least 32 bytes")
		}
		store := commerce.Store{Domain: mode, DB: db}
		if broker := os.Getenv("AMQP_URL"); broker != "" && mode != "identity" {
			brokerCtx, cancel := context.WithCancel(ctx)
			finished := make(chan struct{})
			go func() { defer close(finished); store.RunBroker(brokerCtx, broker) }()
			defer func() { cancel(); <-finished }()
		}
		if mode == "inventory" {
			done := make(chan struct{})
			expiryCtx, cancel := context.WithCancel(ctx)
			go func() { defer close(done); store.RunExpiry(expiryCtx) }()
			defer func() { cancel(); <-done }()
		}

		var cache *redis.Client
		if mode == "catalog" {
			cache, err = redisClient()
			if err != nil {
				return err
			}
			defer cache.Close()
		}
		handler = commerce.API{Store: store, Cache: cache, Key: []byte(key), Secure: env("SECURE_COOKIES", "true") != "false",
			CatalogURL: env("CATALOG_URL", "http://catalog:8080"), Client: &http.Client{Timeout: 3 * time.Second}}.Router()
	}
	var total atomic.Uint64
	wrapped := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/metrics" {
			w.Header().Set("Content-Type", "text/plain; version=0.0.4")
			fmt.Fprintf(w, "# TYPE commercehub_http_requests_total counter\ncommercehub_http_requests_total{service=%q} %d\n", mode, total.Load())
			return
		}
		total.Add(1)
		start := time.Now()
		handler.ServeHTTP(w, r)
		slog.Info("http request", "service", mode, "method", r.Method, "request_id", w.Header().Get("X-Request-Id"), "duration_ms", time.Since(start).Milliseconds())
	})
	server := http.Server{Addr: env("LISTEN_ADDR", ":8080"), Handler: wrapped, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 15 * time.Second, IdleTimeout: 60 * time.Second}
	errc := make(chan error, 1)
	go func() { errc <- server.ListenAndServe() }()
	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return server.Shutdown(shutdown)
	}
}
func redisClient() (*redis.Client, error) {
	redisOpts, err := redis.ParseURL(env("REDIS_URL", "redis://redis:6379/0"))
	if err != nil {
		return nil, err
	}
	redisOpts.ReadTimeout = 500 * time.Millisecond
	redisOpts.WriteTimeout = 500 * time.Millisecond
	redisOpts.DialTimeout = 500 * time.Millisecond
	redisOpts.MaxRetries = -1
	return redis.NewClient(redisOpts), nil
}
func gateway() (http.Handler, error) {
	proxies := map[string]http.Handler{}
	for _, domain := range []string{"identity", "catalog", "inventory", "orders", "payments"} {
		target, err := url.Parse(env(strings.ToUpper(domain)+"_URL", "http://"+domain+":8080"))
		if err != nil {
			return nil, err
		}
		proxy := httputil.NewSingleHostReverseProxy(target)
		proxy.ErrorHandler = func(w http.ResponseWriter, r *http.Request, e error) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(502)
			fmt.Fprintln(w, `{"error":"Service unavailable"}`)
		}
		proxies[domain] = proxy
	}
	cache, err := redisClient()
	if err != nil {
		return nil, err
	}
	rate := redis.NewScript(`local n=redis.call('INCR',KEYS[1]); if n==1 then redis.call('EXPIRE',KEYS[1],60) end; return n`)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" || r.URL.Path == "/readyz" {
			w.WriteHeader(200)
			return
		}
		if r.URL.Path == "/openapi.json" {
			http.ServeFile(w, r, "packages/contracts/openapi.json")
			return
		}
		if r.URL.Path == "/docs" {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			fmt.Fprint(w, `<!doctype html><title>CommerceHub API</title><link rel="stylesheet" href="https://unpkg.com/swagger-ui-dist@5/swagger-ui.css"><div id="swagger-ui"></div><script src="https://unpkg.com/swagger-ui-dist@5/swagger-ui-bundle.js"></script><script>SwaggerUIBundle({url:'/openapi.json',dom_id:'#swagger-ui'})</script>`)
			return
		}
		if !strings.HasPrefix(r.URL.Path, "/api/v1/") {
			http.NotFound(w, r)
			return
		}
		part := strings.Split(strings.TrimPrefix(r.URL.Path, "/api/v1/"), "/")[0]
		domain := map[string]string{"auth": "identity", "products": "catalog", "categories": "catalog", "favorites": "catalog", "manage": "catalog", "inventory": "inventory", "orders": "orders", "payments": "payments"}[part]
		proxy := proxies[domain]
		if proxy == nil {
			http.NotFound(w, r)
			return
		}
		if part == "auth" && (r.URL.Path == "/api/v1/auth/login" || r.URL.Path == "/api/v1/auth/register") {
			// The trusted Next.js proxy shares a bucket. The direct API uses a separate caller bucket.
			ip, _, err := net.SplitHostPort(r.RemoteAddr)
			if err != nil {
				ip = r.RemoteAddr
			}
			n, err := rate.Run(r.Context(), cache, []string{"auth:" + ip}).Int()
			if err != nil {
				gatewayError(w, 503, "Authentication temporarily unavailable")
				return
			}
			if n > 30 {
				w.Header().Set("Retry-After", "60")
				gatewayError(w, 429, "Too many requests")
				return
			}
		}
		proxy.ServeHTTP(w, r)
	}), nil
}
func gatewayError(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	fmt.Fprintf(w, "{\"error\":%q}\n", message)
}
func migrate(ctx context.Context, db *pgxpool.Pool) error {
	files, err := filepath.Glob("infrastructure/migrations/*.sql")
	if err != nil {
		return err
	}
	if len(files) == 0 {
		return errors.New("no migrations found")
	}
	return pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(473826); CREATE TABLE IF NOT EXISTS public.schema_migrations(name text PRIMARY KEY, applied_at timestamptz NOT NULL DEFAULT now())`); err != nil {
			return err
		}
		for _, file := range files {
			result, err := tx.Exec(ctx, `INSERT INTO public.schema_migrations(name) VALUES($1) ON CONFLICT DO NOTHING`, filepath.Base(file))
			if err != nil {
				return err
			}
			if result.RowsAffected() == 0 {
				continue
			}
			raw, err := os.ReadFile(file)
			if err != nil {
				return err
			}
			if _, err = tx.Exec(ctx, string(raw)); err != nil {
				return fmt.Errorf("%s: %w", file, err)
			}
		}
		return nil
	})
}
func seed(ctx context.Context, db *pgxpool.Pool) error {
	pass := os.Getenv("DEMO_PASSWORD")
	if len(pass) < 12 || len(pass) > 72 {
		return errors.New("set a DEMO_PASSWORD containing 12–72 bytes")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(pass), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		for _, role := range []string{"ADMIN", "SELLER", "CUSTOMER"} {
			if _, err := tx.Exec(ctx, `INSERT INTO identity.users(email,password_hash,role) VALUES($1,$2,$3) ON CONFLICT(email) DO NOTHING`, strings.ToLower(role)+"@commercehub.test", hash, role); err != nil {
				return err
			}
		}
		var seller string
		if err := tx.QueryRow(ctx, `SELECT id FROM identity.users WHERE email='seller@commercehub.test' AND role='SELLER'`).Scan(&seller); err != nil {
			return err
		}
		groups := []struct {
			slug, name string
			products   []string
		}{
			{"electronics", "Electronics", []string{"Studio Headphones", "Pocket Speaker", "Field Keyboard", "Desk Charger", "Travel Adapter"}},
			{"fashion", "Fashion", []string{"Everyday Overshirt", "Canvas Jacket", "Ribbed Tee", "Straight Trousers", "Wool Cap"}},
			{"home", "Home", []string{"Dune Table Lamp", "Stoneware Mug", "Arc Vase", "Linen Throw", "Oak Tray"}},
			{"accessories", "Accessories", []string{"Transit Backpack", "Leather Card Case", "Daily Tote", "Field Watch", "Steel Bottle"}},
		}
		for g, group := range groups {
			if _, err := tx.Exec(ctx, `INSERT INTO catalog.categories VALUES($1,$2) ON CONFLICT DO NOTHING`, group.slug, group.name); err != nil {
				return err
			}
			for i, name := range group.products {
				sku := fmt.Sprintf("CH-%02d", g*5+i+1)
				var id string
				err := tx.QueryRow(ctx, `SELECT product_id FROM catalog.variants WHERE sku=$1`, sku).Scan(&id)
				if err == nil {
					continue
				}
				if !errors.Is(err, pgx.ErrNoRows) {
					return err
				}
				if err = tx.QueryRow(ctx, `INSERT INTO catalog.products(seller_id,category,name,description) VALUES($1,$2,$3,$4) RETURNING id`, seller, group.slug, name, "A carefully selected essential for everyday use.").Scan(&id); err != nil {
					return err
				}
				if _, err = tx.Exec(ctx, `INSERT INTO catalog.variants VALUES($1,$2,'Standard',$3)`, sku, id, 2900+900*(g+i)); err != nil {
					return err
				}
				if _, err = tx.Exec(ctx, `INSERT INTO inventory.stock VALUES($1,$2,12)`, sku, seller); err != nil {
					return err
				}
			}
		}
		return nil
	})
}
