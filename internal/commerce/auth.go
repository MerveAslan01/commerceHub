package commerce

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/http"
	"net/mail"
	"slices"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/jackc/pgx/v5"
	"golang.org/x/crypto/bcrypt"
)

const accessLife = 10 * time.Minute
const refreshLife = 7 * 24 * time.Hour

type account struct {
	ID    string `json:"id"`
	Email string `json:"email"`
	Role  string `json:"role"`
}
type credentials struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}
type claims struct {
	Email string `json:"email"`
	Role  string `json:"role"`
	jwt.RegisteredClaims
}
type actorKey struct{}

func actor(r *http.Request) account { return r.Context().Value(actorKey{}).(account) }
func (a API) require(next http.HandlerFunc, roles ...string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie("access")
		if err != nil {
			problem(w, r, 401, "Sign in required")
			return
		}
		token, err := jwt.ParseWithClaims(c.Value, &claims{}, func(t *jwt.Token) (any, error) { return a.Key, nil }, jwt.WithValidMethods([]string{"HS256"}), jwt.WithIssuer("commercehub"), jwt.WithExpirationRequired())
		if err != nil || !token.Valid {
			problem(w, r, 401, "Session expired")
			return
		}
		data := token.Claims.(*claims)
		if len(roles) > 0 && !slices.Contains(roles, data.Role) {
			problem(w, r, 403, "Insufficient permissions")
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		next(w, r.WithContext(context.WithValue(r.Context(), actorKey{}, account{data.Subject, data.Email, data.Role})))
	}
}
func validPassword(s string) bool { return len(s) >= 12 && len(s) <= 72 }
func (a API) register(w http.ResponseWriter, r *http.Request) {
	var body credentials
	if !read(w, r, &body) {
		return
	}
	body.Email = strings.ToLower(strings.TrimSpace(body.Email))
	address, err := mail.ParseAddress(body.Email)
	if err != nil || address.Address != body.Email || len(body.Email) > 254 || !validPassword(body.Password) {
		problem(w, r, 400, "Enter a valid email and a password of 12–72 bytes")
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(body.Password), bcrypt.DefaultCost)
	if err != nil {
		failure(w, r, err)
		return
	}
	var user account
	err = a.DB.QueryRow(r.Context(), `INSERT INTO identity.users(email,password_hash) VALUES($1,$2) RETURNING id,email,role`, body.Email, hash).Scan(&user.ID, &user.Email, &user.Role)
	if err != nil {
		failure(w, r, err)
		return
	}
	reply(w, 201, user)
}
func refreshToken() (string, []byte, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", nil, err
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	return token, digest(token), nil
}
func digest(token string) []byte { hash := sha256.Sum256([]byte(token)); return hash[:] }
func (a API) cookie(w http.ResponseWriter, name, value, path string, age int) {
	http.SetCookie(w, &http.Cookie{Name: name, Value: value, Path: path, MaxAge: age, HttpOnly: true, Secure: a.Secure, SameSite: http.SameSiteStrictMode})
}
func (a API) authorize(w http.ResponseWriter, r *http.Request, user account, refresh string) {
	now := time.Now()
	claim := claims{Email: user.Email, Role: user.Role, RegisteredClaims: jwt.RegisteredClaims{Issuer: "commercehub", Subject: user.ID, IssuedAt: jwt.NewNumericDate(now), ExpiresAt: jwt.NewNumericDate(now.Add(accessLife))}}
	access, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claim).SignedString(a.Key)
	if err != nil {
		failure(w, r, err)
		return
	}
	a.cookie(w, "access", access, "/api/", int(accessLife.Seconds()))
	a.cookie(w, "refresh", refresh, "/api/v1/auth/", int(refreshLife.Seconds()))
	w.Header().Set("Cache-Control", "no-store")
	reply(w, 200, user)
}

var dummyPasswordHash = []byte("$2a$10$N9qo8uLOickgx2ZMRZoMyeIjZAgcfl7p92ldGxad68LJZdL17lhWy")

func (a API) login(w http.ResponseWriter, r *http.Request) {
	var body credentials
	if !read(w, r, &body) {
		return
	}
	var user account
	var hash []byte
	err := a.DB.QueryRow(r.Context(), `SELECT id,email,role,password_hash FROM identity.users WHERE email=$1`, strings.ToLower(strings.TrimSpace(body.Email))).Scan(&user.ID, &user.Email, &user.Role, &hash)
	if errors.Is(err, pgx.ErrNoRows) {
		hash = dummyPasswordHash
	} else if err != nil {
		failure(w, r, err)
		return
	}
	if bcrypt.CompareHashAndPassword(hash, []byte(body.Password)) != nil || err != nil {
		problem(w, r, 401, "Invalid credentials")
		return
	}
	token, hashed, err := refreshToken()
	if err == nil {
		ctx := r.Context()
		err = transaction(ctx, a.DB, func(tx pgx.Tx) error {
			var id string
			if err := tx.QueryRow(ctx, `SELECT id FROM identity.users WHERE id=$1 AND password_hash=$2 FOR SHARE`, user.ID, hash).Scan(&id); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, `INSERT INTO identity.sessions(token_hash,user_id,expires_at) VALUES($1,$2,now()+interval '7 days')`, hashed, id)
			return err
		})
	}
	if errors.Is(err, pgx.ErrNoRows) {
		problem(w, r, 401, "Invalid credentials")
		return
	}
	if err != nil {
		failure(w, r, err)
		return
	}
	a.authorize(w, r, user, token)
}
func (a API) refresh(w http.ResponseWriter, r *http.Request) {
	c, err := r.Cookie("refresh")
	if err != nil {
		problem(w, r, 401, "Sign in required")
		return
	}
	token, hashed, err := refreshToken()
	if err != nil {
		failure(w, r, err)
		return
	}
	ctx := r.Context()
	var user account
	accepted := false
	err = transaction(ctx, a.DB, func(tx pgx.Tx) error {
		var family, userID string
		err := tx.QueryRow(ctx, `SELECT family,user_id FROM identity.sessions WHERE token_hash=$1`, digest(c.Value)).Scan(&family, &userID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `SELECT id FROM identity.users WHERE id=$1 FOR SHARE`, userID); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, family); err != nil {
			return err
		}
		var rotated, valid bool
		err = tx.QueryRow(ctx, `SELECT u.id,u.email,u.role,s.rotated_at IS NOT NULL,s.revoked_at IS NULL AND s.expires_at>now()
   FROM identity.sessions s JOIN identity.users u ON u.id=s.user_id WHERE s.token_hash=$1`, digest(c.Value)).Scan(&user.ID, &user.Email, &user.Role, &rotated, &valid)
		if err != nil {
			return err
		}
		if rotated {
			_, err = tx.Exec(ctx, `UPDATE identity.sessions SET revoked_at=now() WHERE family=$1 AND revoked_at IS NULL`, family)
			return err
		}
		if !valid {
			return nil
		}
		if _, err = tx.Exec(ctx, `UPDATE identity.sessions SET rotated_at=now() WHERE token_hash=$1`, digest(c.Value)); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO identity.sessions(token_hash,user_id,family,expires_at)
   SELECT $2,user_id,family,expires_at FROM identity.sessions WHERE token_hash=$1`, digest(c.Value), hashed)
		accepted = err == nil
		return err
	})
	if err != nil {
		failure(w, r, err)
		return
	}
	if !accepted {
		problem(w, r, 401, "Session expired")
		return
	}
	a.authorize(w, r, user, token)
}
func (a API) logout(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie("refresh"); err == nil {
		ctx := r.Context()
		err := transaction(ctx, a.DB, func(tx pgx.Tx) error {
			var family string
			err := tx.QueryRow(ctx, `SELECT family FROM identity.sessions WHERE token_hash=$1`, digest(cookie.Value)).Scan(&family)
			if errors.Is(err, pgx.ErrNoRows) {
				return nil
			}
			if err != nil {
				return err
			}
			if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, family); err != nil {
				return err
			}
			_, err = tx.Exec(ctx, `UPDATE identity.sessions SET revoked_at=now() WHERE family=$1`, family)
			return err
		})
		if err != nil {
			failure(w, r, err)
			return
		}
	}
	a.cookie(w, "access", "", "/api/", -1)
	a.cookie(w, "refresh", "", "/api/v1/auth/", -1)
	w.WriteHeader(204)
}
func (a API) me(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	reply(w, 200, actor(r))
}
func (a API) password(w http.ResponseWriter, r *http.Request) {
	var p struct {
		Current string `json:"current"`
		Next    string `json:"next"`
	}
	if !read(w, r, &p) {
		return
	}
	if !validPassword(p.Next) {
		problem(w, r, 400, "Use a password of 12–72 bytes")
		return
	}
	user := actor(r)
	var old []byte
	if err := a.DB.QueryRow(r.Context(), `SELECT password_hash FROM identity.users WHERE id=$1`, user.ID).Scan(&old); err != nil {
		failure(w, r, err)
		return
	}
	if bcrypt.CompareHashAndPassword(old, []byte(p.Current)) != nil {
		problem(w, r, 401, "Current password is incorrect")
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(p.Next), bcrypt.DefaultCost)
	if err != nil {
		failure(w, r, err)
		return
	}
	err = transaction(r.Context(), a.DB, func(tx pgx.Tx) error {
		result, err := tx.Exec(r.Context(), `UPDATE identity.users SET password_hash=$2 WHERE id=$1 AND password_hash=$3`, user.ID, hash, old)
		if err != nil {
			return err
		}
		if result.RowsAffected() == 0 {
			return pgx.ErrNoRows
		}
		_, err = tx.Exec(r.Context(), `UPDATE identity.sessions SET revoked_at=now() WHERE user_id=$1`, user.ID)
		return err
	})
	if err != nil {
		failure(w, r, err)
		return
	}
	a.cookie(w, "access", "", "/api/", -1)
	a.cookie(w, "refresh", "", "/api/v1/auth/", -1)
	w.WriteHeader(204)
}
func (a API) customers(w http.ResponseWriter, r *http.Request) {
	limit, offset := pagination(r)
	rows, err := a.DB.Query(r.Context(), `SELECT id,email,role FROM identity.users WHERE role='CUSTOMER' ORDER BY created_at DESC,id LIMIT $1 OFFSET $2`, limit, offset)
	if err != nil {
		failure(w, r, err)
		return
	}
	result, err := pgx.CollectRows(rows, pgx.RowToStructByPos[account])
	if err != nil {
		failure(w, r, err)
		return
	}
	reply(w, 200, result)
}
