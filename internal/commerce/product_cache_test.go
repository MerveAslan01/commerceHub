package commerce

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/redis/go-redis/v9"
)

func TestPostgresProductDetailCache(t *testing.T) {
	redisURL := os.Getenv("TEST_REDIS_URL")
	if redisURL == "" {
		t.Skip("TEST_REDIS_URL is required for Redis integration")
	}
	db := database(t)
	ctx := t.Context()
	options, err := redis.ParseURL(redisURL)
	if err != nil {
		t.Fatal(err)
	}
	cache := redis.NewClient(options)
	t.Cleanup(func() { _ = cache.Close() })
	if err := cache.Ping(ctx).Err(); err != nil {
		t.Fatal(err)
	}

	id, seller := uuid(t, db), uuid(t, db)
	p := product{
		Category: "cache-fixture",
		Name:     "Original",
		Active:   true,
		Variants: []variant{{SKU: "CACHE-" + id, Label: "Standard", Price: 100}},
	}
	if _, err := db.Exec(ctx, `INSERT INTO catalog.categories VALUES($1,'Cache fixture') ON CONFLICT DO NOTHING`, p.Category); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO catalog.products(id,seller_id,category,name) VALUES($1,$2,$3,$4)`, id, seller, p.Category, p.Name); err != nil {
		t.Fatal(err)
	}

	api := API{Store: Store{"catalog", db}, Cache: cache, Key: []byte(testKey)}
	handler := api.Router()
	call := func(h http.Handler, method, path string, body []byte, token string) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(ctx, method, "/api/v1"+path, bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Commerce-Action", "1")
		if token != "" {
			req.AddCookie(&http.Cookie{Name: "access", Value: token})
		}
		result := httptest.NewRecorder()
		h.ServeHTTP(result, req)
		return result
	}
	expectProduct := func(result *httptest.ResponseRecorder, name string) {
		t.Helper()
		var got product
		if result.Code != 200 || json.Unmarshal(result.Body.Bytes(), &got) != nil || got.Name != name {
			t.Fatalf("expected product %q, got HTTP %d: %s", name, result.Code, result.Body)
		}
	}

	path := "/products/" + id
	expectProduct(call(handler, "GET", path, nil, ""), "Original")
	ttl, err := cache.TTL(ctx, api.productCacheKey(ctx, id)).Result()
	if err != nil || ttl <= 0 || ttl > productTTL {
		t.Fatalf("unexpected cache TTL %s: %v", ttl, err)
	}
	cacheOnly := API{Store: Store{Domain: "catalog"}, Cache: cache}.Router()
	expectProduct(call(cacheOnly, "GET", "/products/"+strings.ToUpper(id), nil, ""), "Original")

	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims{
		Role: "SELLER",
		RegisteredClaims: jwt.RegisteredClaims{
			Subject: seller, Issuer: "commercehub", ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Minute)),
		},
	}).SignedString([]byte(testKey))
	if err != nil {
		t.Fatal(err)
	}
	p.Name = "Updated"
	body, _ := json.Marshal(p)
	// PostgreSQL also accepts UUIDs without hyphens for management routes.
	updatePath := "/manage/products/" + strings.ReplaceAll(id, "-", "")
	expectProduct(call(handler, "PUT", updatePath, body, token), "Updated")
	expectProduct(call(handler, "GET", path, nil, ""), "Updated")

	offlineCache := redis.NewClient(options)
	_ = offlineCache.Close()
	fallback := API{Store: Store{"catalog", db}, Cache: offlineCache}.Router()
	expectProduct(call(fallback, "GET", path, nil, ""), "Updated")

	p.Active = false
	body, _ = json.Marshal(p)
	expectProduct(call(handler, "PUT", updatePath, body, token), "Updated")
	if result := call(handler, "GET", path, nil, ""); result.Code != http.StatusNotFound {
		t.Fatalf("deactivated product returned HTTP %d: %s", result.Code, result.Body)
	}
}
