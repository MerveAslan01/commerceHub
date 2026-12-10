package commerce

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
)

func (a API) favorites(w http.ResponseWriter, r *http.Request) {
	limit, offset := pagination(r)
	rows, err := a.DB.Query(r.Context(), productQuery+`
 JOIN catalog.favorites f ON f.product_id=p.id
 WHERE f.customer_id=$1 AND p.active
 ORDER BY f.created_at DESC, f.product_id LIMIT $2 OFFSET $3`, actor(r).ID, limit, offset)
	if err != nil {
		failure(w, r, err)
		return
	}
	products, err := pgx.CollectRows(rows, pgx.RowToStructByPos[product])
	if err != nil {
		failure(w, r, err)
		return
	}
	reply(w, http.StatusOK, products)
}

func (a API) favoriteStatus(w http.ResponseWriter, r *http.Request) {
	var saved bool
	err := a.DB.QueryRow(r.Context(), `SELECT EXISTS (
 SELECT 1 FROM catalog.favorites f JOIN catalog.products p ON p.id=f.product_id
 WHERE f.customer_id=$1 AND f.product_id=$2 AND p.active)`, actor(r).ID, chi.URLParam(r, "id")).Scan(&saved)
	if err != nil {
		failure(w, r, err)
		return
	}
	reply(w, http.StatusOK, map[string]bool{"saved": saved})
}

func (a API) saveFavorite(w http.ResponseWriter, r *http.Request) {
	var found bool
	err := a.DB.QueryRow(r.Context(), `WITH selected AS (
 SELECT id FROM catalog.products WHERE id=$2 AND active
 ), inserted AS (
 INSERT INTO catalog.favorites(customer_id,product_id)
 SELECT $1,id FROM selected ON CONFLICT DO NOTHING
 )
 SELECT EXISTS (SELECT 1 FROM selected)`, actor(r).ID, chi.URLParam(r, "id")).Scan(&found)
	if err != nil {
		failure(w, r, err)
		return
	}
	if !found {
		problem(w, r, http.StatusNotFound, "Product not found")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a API) removeFavorite(w http.ResponseWriter, r *http.Request) {
	_, err := a.DB.Exec(r.Context(), `DELETE FROM catalog.favorites WHERE customer_id=$1 AND product_id=$2`, actor(r).ID, chi.URLParam(r, "id"))
	if err != nil {
		failure(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
