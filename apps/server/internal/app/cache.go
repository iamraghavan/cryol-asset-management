package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
)

// ResponseCache is optional. Authentication always hits PostgreSQL; Redis never
// decides identity or permission. Unavailable Redis falls through to the database.
type ResponseCache struct {
	client   *redis.Client
	instance string
}

func NewResponseCache(ctx context.Context, address string, pool *pgxpool.Pool) (*ResponseCache, error) {
	if address == "" {
		return &ResponseCache{}, nil
	}
	options, err := redis.ParseURL(address)
	if err != nil {
		return nil, errors.New("invalid CRYOL_REDIS_URL")
	}
	options.DialTimeout = 200 * time.Millisecond
	options.ReadTimeout = 200 * time.Millisecond
	options.WriteTimeout = 200 * time.Millisecond
	options.ContextTimeoutEnabled = true
	options.MaxRetries = -1
	options.PoolSize = 4
	options.PoolTimeout = 200 * time.Millisecond
	var instance string
	if err := pool.QueryRow(ctx, "SELECT id::text FROM installation_info WHERE singleton").Scan(&instance); err != nil {
		return nil, err
	}
	return &ResponseCache{client: redis.NewClient(options), instance: instance}, nil
}
func (c *ResponseCache) Close() {
	if c.client != nil {
		_ = c.client.Close()
	}
}

type cachedResponse struct {
	http.ResponseWriter
	body     bytes.Buffer
	status   int
	overflow bool
}

func (w *cachedResponse) WriteHeader(status int) {
	if w.status == 0 {
		w.status = status
		w.ResponseWriter.WriteHeader(status)
	}
}
func (w *cachedResponse) Write(data []byte) (int, error) {
	if w.status == 0 {
		w.WriteHeader(200)
	}
	if w.body.Len()+len(data) <= 65536 && !w.overflow {
		_, _ = w.body.Write(data)
	} else {
		w.overflow = true
	}
	return w.ResponseWriter.Write(data)
}
func (c *ResponseCache) Middleware(pool *pgxpool.Pool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if c.client == nil {
				next.ServeHTTP(w, r)
				return
			}
			namespace := "cryol:" + c.instance + ":" + requestOrganization(r) + ":"
			if r.Method != "GET" {
				record := &cachedResponse{ResponseWriter: w}
				next.ServeHTTP(record, r)
				if record.status >= 200 && record.status < 300 {
					ctx, cancel := context.WithTimeout(context.Background(), 250*time.Millisecond)
					defer cancel()
					_ = c.client.Incr(ctx, namespace+"revision").Err()
				}
				return
			}
			permission := ""
			switch r.URL.Path {
			case "/api/v1/dashboard/summary":
				permission = "assets.read"
			case "/api/v1/agents/summary":
				permission = "agents.read"
			case "/api/v1/operations/summary":
			default:
				next.ServeHTTP(w, r)
				return
			}
			user, ok := authorize(w, r, pool, permission)
			if !ok {
				return
			}
			if r.URL.Path == "/api/v1/operations/summary" && !user.Can("people.read") && !user.Can("licenses.read") && !user.Can("assets.read") {
				fail(w, r, 403, "ACCESS_DENIED", "No business summary modules are enabled.")
				return
			}
			permissions := append([]string(nil), user.Permissions...)
			sort.Strings(permissions)
			digest := sha256.Sum256([]byte(strings.Join(permissions, "\n")))
			ctx, cancel := context.WithTimeout(r.Context(), 250*time.Millisecond)
			revision, err := c.client.Get(ctx, namespace+"revision").Result()
			cancel()
			if err != nil && !errors.Is(err, redis.Nil) {
				next.ServeHTTP(w, r)
				return
			}
			key := namespace + revision + ":" + user.ID + ":" + hex.EncodeToString(digest[:]) + ":" + r.URL.RequestURI()
			ctx, cancel = context.WithTimeout(r.Context(), 250*time.Millisecond)
			data, err := c.client.Get(ctx, key).Bytes()
			cancel()
			if err == nil && len(data) <= 65536 {
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set("Cache-Control", "no-store")
				w.WriteHeader(200)
				_, _ = w.Write(data)
				return
			}
			record := &cachedResponse{ResponseWriter: w}
			next.ServeHTTP(record, r)
			if record.status == 200 && !record.overflow && record.Header().Get("Set-Cookie") == "" {
				ctx, cancel := context.WithTimeout(context.Background(), 250*time.Millisecond)
				defer cancel()
				_ = c.client.Set(ctx, key, record.body.Bytes(), 30*time.Second).Err()
			}
		})
	}
}
