package commerce

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/jackc/pgx/v5"
	"github.com/redis/go-redis/v9"
)

type variant struct {
	SKU   string `json:"sku"`
	Label string `json:"label"`
	Price int64  `json:"price"`
}
type product struct {
	ID          string    `json:"id"`
	Seller      string    `json:"seller"`
	Category    string    `json:"category"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	Image       string    `json:"image"`
	Active      bool      `json:"active"`
	Variants    []variant `json:"variants"`
}

const productQuery = `SELECT p.id,p.seller_id,p.category,p.name,p.description,p.image,p.active,
 COALESCE((SELECT jsonb_agg(jsonb_build_object('sku',v.sku,'label',v.label,'price',v.price) ORDER BY v.price,v.sku) FROM catalog.variants v WHERE v.product_id=p.id),'[]')
 FROM catalog.products p`

func (a API) products(w http.ResponseWriter, r *http.Request) {
	limit, offset := pagination(r)
	q := r.URL.Query()
	order := "p.created_at DESC,p.id"
	switch q.Get("sort") {
	case "name":
		order = "p.name,p.id"
	case "price":
		order = "(SELECT min(v.price) FROM catalog.variants v WHERE v.product_id=p.id),p.id"
	}
	manage := strings.HasPrefix(r.URL.Path, "/api/v1/manage/")
	owner := ""
	if len(q.Get("q")) > 200 {
		problem(w, r, 400, "Search term too long")
		return
	}
	if manage && actor(r).Role == "SELLER" {
		owner = actor(r).ID
	}
	rows, err := a.DB.Query(r.Context(), productQuery+` WHERE ($1 OR p.active) AND ($2='' OR p.seller_id=NULLIF($2,'')::uuid)
  AND ($3='' OR p.category=$3) AND (strpos(lower(p.name),lower($4))>0 OR strpos(lower(p.description),lower($4))>0 OR $4='')
  ORDER BY `+order+` LIMIT $5 OFFSET $6`, manage, owner, q.Get("category"), q.Get("q"), limit, offset)
	if err != nil {
		failure(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[product])
	if err != nil {
		failure(w, r, err)
		return
	}
	reply(w, 200, list)
}

const productTTL = 60 * time.Second
const productCachePrefix = "commercehub:product:"

var canonicalProductID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func (a API) productCacheKey(ctx context.Context, id string) string {
	id = strings.ToLower(id)
	if a.Cache == nil || !canonicalProductID.MatchString(id) {
		return ""
	}
	prefix := productCachePrefix + id
	generation, err := a.Cache.Get(ctx, prefix+":generation").Result()
	if err == redis.Nil {
		generation = "0"
	} else if err != nil {
		return ""
	}
	return prefix + ":data:" + generation
}

func (a API) product(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := chi.URLParam(r, "id")
	// Resolve the generation before querying PostgreSQL so a concurrent
	// update cannot make this read populate the new generation with old data.
	key := a.productCacheKey(ctx, id)
	var p product
	if key != "" {
		if payload, err := a.Cache.Get(ctx, key).Bytes(); err == nil &&
			json.Unmarshal(payload, &p) == nil && p.Active && p.ID == strings.ToLower(id) {
			reply(w, 200, p)
			return
		}
	}
	err := a.DB.QueryRow(ctx, productQuery+` WHERE p.id=$1 AND p.active`, id).Scan(&p.ID, &p.Seller, &p.Category, &p.Name, &p.Description, &p.Image, &p.Active, &p.Variants)
	if err != nil {
		failure(w, r, err)
		return
	}
	if key != "" {
		if payload, err := json.Marshal(p); err == nil {
			_ = a.Cache.Set(ctx, key, payload, productTTL).Err()
		}
	}
	reply(w, 200, p)
}

type category struct {
	Slug string `json:"slug"`
	Name string `json:"name"`
}

const categoryGeneration = "commercehub:categories:generation"
const categoryTTL = 30 * time.Second

func (a API) categoryCacheKey(ctx context.Context) string {
	if a.Cache == nil {
		return ""
	}
	generation, err := a.Cache.Get(ctx, categoryGeneration).Result()
	if err == redis.Nil {
		generation = "0"
	} else if err != nil {
		return ""
	}
	return "commercehub:categories:" + generation
}

func (a API) categories(w http.ResponseWriter, r *http.Request) {
	key := a.categoryCacheKey(r.Context())
	if key != "" {
		payload, err := a.Cache.Get(r.Context(), key).Bytes()
		if err == nil {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(payload)
			return
		}
	}
	rows, err := a.DB.Query(r.Context(), `SELECT slug,name FROM catalog.categories ORDER BY name`)
	if err != nil {
		failure(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[category])
	if err != nil {
		failure(w, r, err)
		return
	}
	if key != "" {
		if body, err := json.Marshal(list); err == nil {
			_ = a.Cache.Set(r.Context(), key, body, categoryTTL).Err()
		}
	}
	reply(w, 200, list)
}

var slugPattern = regexp.MustCompile("^[a-z0-9][a-z0-9-]{0,63}$")
var imagePath = regexp.MustCompile(`^/[a-zA-Z0-9/_-]+\.(png|jpg|jpeg|webp|avif)$`)
var skuPattern = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$")

func (a API) category(w http.ResponseWriter, r *http.Request) {
	var c struct {
		Name string `json:"name"`
	}
	if !read(w, r, &c) {
		return
	}
	slug := chi.URLParam(r, "slug")
	if !slugPattern.MatchString(slug) || strings.TrimSpace(c.Name) == "" || len(c.Name) > 100 {
		problem(w, r, 400, "Invalid category")
		return
	}
	_, err := a.DB.Exec(r.Context(), `INSERT INTO catalog.categories VALUES($1,$2) ON CONFLICT(slug) DO UPDATE SET name=excluded.name`, slug, c.Name)
	if err != nil {
		failure(w, r, err)
		return
	}
	if a.Cache != nil {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), time.Second)
		defer cancel()
		_ = a.Cache.Incr(ctx, categoryGeneration).Err()
	}
	w.WriteHeader(204)
}
func (a API) saveProduct(w http.ResponseWriter, r *http.Request) {
	var p product
	if !read(w, r, &p) {
		return
	}
	if strings.TrimSpace(p.Name) == "" || len(p.Name) > 150 || len(p.Description) > 5000 || (p.Image != "" && !imagePath.MatchString(p.Image)) || len(p.Image) > 1000 || len(p.Variants) == 0 || len(p.Variants) > 20 {
		problem(w, r, 400, "Invalid product")
		return
	}
	seen := map[string]bool{}
	for _, v := range p.Variants {
		if !skuPattern.MatchString(v.SKU) || seen[v.SKU] || v.Price < 1 || v.Price > 100000000 || len(v.Label) > 100 {
			problem(w, r, 400, "Invalid variant")
			return
		}
		seen[v.SKU] = true
	}
	p.ID = chi.URLParam(r, "id")
	var updatedID string
	user := actor(r)
	ctx := r.Context()
	err := transaction(ctx, a.DB, func(tx pgx.Tx) error {
		if p.ID == "" {
			p.Seller = user.ID
			if err := tx.QueryRow(ctx, `INSERT INTO catalog.products(seller_id,category,name,description,image,active) VALUES($1,$2,$3,$4,$5,$6) RETURNING id`, p.Seller, p.Category, p.Name, p.Description, p.Image, p.Active).Scan(&p.ID); err != nil {
				return err
			}
		} else {
			if err := tx.QueryRow(ctx, `UPDATE catalog.products SET category=$2,name=$3,description=$4,image=$5,active=$6
     WHERE id=$1 AND ($7 OR seller_id=$8) RETURNING seller_id,id`, p.ID, p.Category, p.Name, p.Description, p.Image, p.Active, user.Role == "ADMIN", user.ID).Scan(&p.Seller, &updatedID); err != nil {
				return err
			}
		}
		for _, v := range p.Variants {
			var created bool
			err := tx.QueryRow(ctx, `INSERT INTO catalog.variants(sku,product_id,label,price) VALUES($1,$2,$3,$4)
    ON CONFLICT(sku) DO UPDATE SET label=excluded.label,price=excluded.price WHERE catalog.variants.product_id=excluded.product_id
    RETURNING xmax=0`, v.SKU, p.ID, v.Label, v.Price).Scan(&created)
			if err != nil {
				return err
			}
			if created {
				if err = emit(ctx, tx, "catalog", "VariantCreated", Payload{Items: []Item{{SKU: v.SKU, Seller: p.Seller}}, RequestID: middleware.GetReqID(ctx)}); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		failure(w, r, err)
		return
	}
	if a.Cache != nil && updatedID != "" {
		cacheCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
		defer cancel()
		_ = a.Cache.Incr(cacheCtx, productCachePrefix+updatedID+":generation").Err()
	}
	reply(w, 200, p)
}
func (a API) quote(w http.ResponseWriter, r *http.Request) {
	var skus []string
	if !read(w, r, &skus) {
		return
	}
	if len(skus) == 0 || len(skus) > 30 {
		problem(w, r, 400, "Invalid item count")
		return
	}
	rows, err := a.DB.Query(r.Context(), `SELECT v.sku,p.seller_id,p.name,v.price,0 FROM catalog.variants v JOIN catalog.products p ON p.id=v.product_id
  WHERE p.active AND v.sku=ANY($1)`, skus)
	if err != nil {
		failure(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Item])
	if err != nil {
		failure(w, r, err)
		return
	}
	reply(w, 200, list)
}

func (a API) managedProduct(w http.ResponseWriter, r *http.Request) {
	var p product
	u := actor(r)
	err := a.DB.QueryRow(r.Context(), productQuery+` WHERE p.id=$1 AND ($2 OR p.seller_id=$3)`, chi.URLParam(r, "id"), u.Role == "ADMIN", u.ID).Scan(&p.ID, &p.Seller, &p.Category, &p.Name, &p.Description, &p.Image, &p.Active, &p.Variants)
	if err != nil {
		failure(w, r, err)
		return
	}
	reply(w, 200, p)
}
